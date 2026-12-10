package ports

import (
	"context"

	"github.com/google/uuid"
)

type DriverLocker interface {
	// Reserve returns false, nil for ordinary contention; a non-nil error
	// indicates an execution or dependency failure, never a lost reservation race.
	Reserve(ctx context.Context, driverID uuid.UUID, ownerID uuid.UUID) (bool, error)
	Release(ctx context.Context, driverID uuid.UUID, ownerID uuid.UUID) (bool, error)
	ForceRelease(ctx context.Context, driverID uuid.UUID) error
}
