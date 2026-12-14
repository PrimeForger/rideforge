package ports

import (
	"context"
	"database/sql"
	"errors"
	"github.com/google/uuid"
	"time"
)

var (
	ErrUnauthenticated       = errors.New("invalid authentication")
	ErrForbidden             = errors.New("access denied")
	ErrIdentityUnavailable   = errors.New("identity dependency unavailable")
	ErrAccountNotProvisioned = errors.New("account bootstrap required")
	ErrRateLimited           = errors.New("rate limit exceeded")
)

// VerifiedIdentity is populated only by a trusted credential verifier. Subject is opaque.
type VerifiedIdentity struct {
	Issuer          string
	Subject         string
	ExpiresAt       time.Time
	AuthenticatedAt time.Time
}

type IdentityVerifier interface {
	Verify(context.Context, string) (VerifiedIdentity, error)
	VerifyCurrent(context.Context, string) (VerifiedIdentity, error)
}

type AppVerifier interface {
	VerifyApp(context.Context, string) error
}

type IdentityTelemetry interface {
	ObserveIdentity(stage, outcome string, elapsed time.Duration)
}

type SessionSecurityObserver interface {
	SessionEnded(context.Context, uuid.UUID, string)
}

// Principal carries RideForge-owned identifiers, never client role claims.
type Principal struct {
	AccountID        uuid.UUID `json:"account_id"`
	RiderID          uuid.UUID `json:"rider_id"`
	DriverID         uuid.UUID `json:"driver_id,omitempty"`
	Revision         int64     `json:"authorization_revision"`
	DriverApproval   string    `json:"driver_approval,omitempty"`
	ActiveAssignment bool      `json:"-"`
	ExpiresAt        time.Time `json:"credential_expires_at"`
}

type IdentityRepository interface {
	Resolve(context.Context, VerifiedIdentity) (Principal, error)
	Bootstrap(context.Context, VerifiedIdentity) (Principal, error)
}

type AbuseLimiter interface {
	Allow(context.Context, string, int, time.Duration) (bool, error)
}

// BusinessAuthorizer fences durable decisions against concurrent account changes.
type BusinessAuthorizer interface {
	AuthorizeTx(context.Context, *sql.Tx, Principal, bool, bool) error
	AuthorizeOfferTx(context.Context, *sql.Tx, uuid.UUID, uuid.UUID) error
}

type principalKey struct{}

func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}
func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok && p.AccountID != uuid.Nil
}
