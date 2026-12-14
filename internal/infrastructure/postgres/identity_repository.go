package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type IdentityRepository struct{ db *sql.DB }

// SessionEnded is best-effort audit evidence; durable status changes are separately audited by triggers.
func (r *IdentityRepository) SessionEnded(ctx context.Context, account uuid.UUID, reason string) {
	switch reason {
	case "expired", "revoked", "unavailable":
	default:
		reason = "other"
	}
	_, err := r.db.ExecContext(ctx, `INSERT INTO security_audit_records(account_id,event_type) VALUES($1,$2)`, account, "session_"+reason)
	outcome := "recorded"
	if err != nil {
		outcome = "unavailable"
	}
	observability.IdentitySessionEvents.WithLabelValues(reason, outcome).Inc()
}

func NewIdentityRepository(db *sql.DB) *IdentityRepository { return &IdentityRepository{db: db} }

type identityQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func resolveIdentity(ctx context.Context, q identityQuery, id ports.VerifiedIdentity) (ports.Principal, error) {
	var p ports.Principal
	var status string
	err := q.QueryRowContext(ctx, `SELECT a.id,a.status,a.authorization_revision,
 COALESCE(r.id,'00000000-0000-0000-0000-000000000000'::uuid),
 COALESCE(d.id,'00000000-0000-0000-0000-000000000000'::uuid),COALESCE(d.approval_status,''),
 EXISTS(SELECT 1 FROM rides WHERE driver_id=d.id AND status IN ('ACCEPTED','ARRIVED','STARTED'))
 FROM external_identities e JOIN accounts a ON a.id=e.account_id
 LEFT JOIN riders r ON r.account_id=a.id LEFT JOIN drivers d ON d.account_id=a.id
 WHERE e.issuer=$1 AND e.subject=$2`, id.Issuer, id.Subject).Scan(&p.AccountID, &status, &p.Revision, &p.RiderID, &p.DriverID, &p.DriverApproval, &p.ActiveAssignment)
	if errors.Is(err, sql.ErrNoRows) {
		return p, ports.ErrAccountNotProvisioned
	}
	if err != nil {
		return p, fmt.Errorf("resolve internal identity: %w", ports.ErrIdentityUnavailable)
	}
	if status != "ACTIVE" {
		return p, ports.ErrForbidden
	}
	return p, nil
}
func (r *IdentityRepository) Resolve(ctx context.Context, id ports.VerifiedIdentity) (ports.Principal, error) {
	return resolveIdentity(ctx, r.db, id)
}
func (r *IdentityRepository) Bootstrap(ctx context.Context, id ports.VerifiedIdentity) (ports.Principal, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return ports.Principal{}, ports.ErrIdentityUnavailable
	}
	defer tx.Rollback()
	// Transaction-scoped lock avoids orphan accounts on concurrent first login.
	// Hash collisions serialize unrelated logins; uniqueness remains the correctness authority.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, id.Issuer+"\n"+id.Subject); err != nil {
		return ports.Principal{}, ports.ErrIdentityUnavailable
	}
	p, err := resolveIdentity(ctx, tx, id)
	if errors.Is(err, ports.ErrAccountNotProvisioned) {
		accountID, riderID := uuid.New(), uuid.New()
		for _, stmt := range []struct {
			q    string
			args []any
		}{
			{`INSERT INTO accounts(id) VALUES($1)`, []any{accountID}},
			{`INSERT INTO external_identities(issuer,subject,account_id) VALUES($1,$2,$3)`, []any{id.Issuer, id.Subject, accountID}},
			{`INSERT INTO riders(id,account_id) VALUES($1,$2)`, []any{riderID, accountID}},
			{`INSERT INTO security_audit_records(account_id,event_type) VALUES($1,'account_created')`, []any{accountID}},
		} {
			if _, err = tx.ExecContext(ctx, stmt.q, stmt.args...); err != nil {
				return p, ports.ErrIdentityUnavailable
			}
		}
		p, err = resolveIdentity(ctx, tx, id)
	}
	if err != nil {
		return p, err
	}
	if err = tx.Commit(); err != nil {
		return p, ports.ErrIdentityUnavailable
	}
	return p, nil
}
