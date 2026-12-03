package ports

import (
	"context"

	"github.com/google/uuid"
)

// AcceptedLocation is a Redis snapshot written by the authenticated location
// script. It is evidence for a conditional repair, never a fresh GPS update.
type AcceptedLocation struct {
	Latitude       float64
	Longitude      float64
	Session        string
	Sequence       int64
	StatusRevision int64
}

type SpatialRecoveryStore interface {
	EnsureOnline(ctx context.Context, driverID uuid.UUID, statusRevision int64) (bool, error)
	ApplyStatus(ctx context.Context, driverID uuid.UUID, status string, revision int64) (bool, error)
	ReadAcceptedLocation(ctx context.Context, driverID uuid.UUID) (AcceptedLocation, bool, error)
	RepairAcceptedLocation(ctx context.Context, driverID uuid.UUID, location AcceptedLocation, cell string) (bool, error)
	SweepSpatialPage(ctx context.Context, count int64) (int, error)
}
