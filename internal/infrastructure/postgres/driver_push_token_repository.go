package postgres

import (
	"context"
	"database/sql"
	"github.com/ashadashraf/ride-hail-app/internal/ports"

	"github.com/google/uuid"
)

type DriverPushTokenRepository struct {
	db *sql.DB
}

func NewDriverPushTokenRepository(db *sql.DB) *DriverPushTokenRepository {
	return &DriverPushTokenRepository{db: db}
}

func (r *DriverPushTokenRepository) UpsertTx(
	ctx context.Context,
	tx *sql.Tx,
	driverID uuid.UUID,
	deviceID string,
	platform string,
	token string,
) error {
	if p, ok := ports.PrincipalFromContext(ctx); ok {
		if p.DriverID != driverID {
			return ports.ErrForbidden
		}
		if err := NewIdentityRepository(r.db).AuthorizeTx(ctx, tx, p, true, false); err != nil {
			return err
		}
	}
	_, err := tx.ExecContext(ctx, driverPushTokenUpsertTx, driverID, deviceID, platform, token)

	return err
}

func (r *DriverPushTokenRepository) GetActiveTokens(
	ctx context.Context,
	driverID uuid.UUID,
) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, driverPushTokenGetActiveTokens, driverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var tokens []string

	for rows.Next() {
		var token string
		if err := rows.Scan(&token); err != nil {
			return nil, err
		}
		tokens = append(tokens, token)
	}

	return tokens, rows.Err()
}
