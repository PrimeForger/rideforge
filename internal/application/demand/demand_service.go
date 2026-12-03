package demand

import (
	"context"
	"errors"
	"fmt"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type DemandService struct {
	demandStore ports.CellDemandStore
	rideRepo    ports.RideRepository
	h3          ports.H3CellCalculator
	log         *zap.Logger
}

func NewDemandService(store ports.CellDemandStore, h3 ports.H3CellCalculator, repo ports.RideRepository, log *zap.Logger) *DemandService {
	return &DemandService{demandStore: store, rideRepo: repo, h3: h3, log: log}
}

// ProjectRide treats the event as a notification to read current PostgreSQL
// state. Delayed or duplicate events cannot reapply an older ride state.
func (s *DemandService) ProjectRide(ctx context.Context, id uuid.UUID) error {
	r, err := s.rideRepo.GetByID(ctx, id)
	if err != nil {
		return fmt.Errorf("load ride for demand projection: %w", err)
	}
	active := r.Status == ride.StatusRequested || r.Status == ride.StatusMatching
	cell := ""
	if active {
		cell, err = s.h3.CellForLocation(r.PickupLatitude, r.PickupLongitude)
		if err != nil {
			return fmt.Errorf("derive demand cell: %w", err)
		}
	}
	_, err = s.demandStore.ProjectRideDemand(ctx, id, r.Version, cell, active)
	return err
}

func (s *DemandService) GetCellDemand(ctx context.Context, cell string) (int, error) {
	if cell == "" {
		return 0, errors.New("cell_id is required")
	}
	return s.demandStore.GetCellDemand(ctx, cell)
}

func (s *DemandService) GetMultiCellDemand(ctx context.Context, cells []string) (map[string]int, error) {
	return s.demandStore.GetMultiCellDemand(ctx, cells)
}
