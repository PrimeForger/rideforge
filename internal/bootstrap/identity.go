package bootstrap

import (
	"context"
	"database/sql"

	"github.com/ashadashraf/ride-hail-app/internal/application/identity"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	firebaseadapter "github.com/ashadashraf/ride-hail-app/internal/infrastructure/firebase"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
)

func NewSessionSecurityObserver(db *sql.DB) ports.SessionSecurityObserver {
	return postgres.NewIdentityRepository(db)
}

// BuildIdentity runs once in an API process, never in the worker composition path.
func BuildIdentity(ctx context.Context, db *sql.DB, limiter ports.AbuseLimiter) (*identity.Service, ports.AppVerifier, error) {
	cfg := config.LoadIdentity()
	if err := cfg.Validate(); err != nil {
		return nil, nil, err
	}
	verifier, _, err := firebaseadapter.New(ctx, cfg.ProjectID)
	if err != nil {
		return nil, nil, err
	}
	var appVerifier ports.AppVerifier
	if cfg.AppCheckMode != "off" {
		appVerifier, err = firebaseadapter.NewAppCheck(ctx, cfg.ProjectNumber)
		if err != nil {
			return nil, nil, err
		}
	}
	service := identity.NewService(verifier, postgres.NewIdentityRepository(db))
	service.SetTelemetry(observability.IdentityTelemetry{})
	service.SetBootstrapLimiter(limiter)
	return service, appVerifier, nil
}
