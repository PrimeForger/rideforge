package ports

import (
	"context"

	"github.com/google/uuid"
)

type CellDemandStore interface {
	GetCellDemand(ctx context.Context, cellID string) (int, error)
	GetMultiCellDemand(ctx context.Context, cellIDs []string) (map[string]int, error)
	ListDemandCells(ctx context.Context) ([]string, error)
	ProjectRideDemand(ctx context.Context, rideID uuid.UUID, version int, cellID string, active bool) (bool, error)
	ScanDemandRides(ctx context.Context, cursor uint64, count int64) ([]uuid.UUID, uint64, error)
	RemoveMissingRide(ctx context.Context, rideID uuid.UUID) error
}
