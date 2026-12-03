package demand

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type DemandRecoveryResult struct {
	TotalActiveRides int
	TotalCells       int
	Duration         time.Duration
	More             bool
}

type activeRidePager interface {
	ListActiveRidePage(context.Context, uuid.UUID, int) ([]*ride.Ride, error)
}

type DemandRecoveryService struct {
	rideRepo    ports.RideRepository
	h3          ports.H3CellCalculator
	demandStore ports.CellDemandStore
	log         *zap.Logger
	mu          sync.Mutex
	activeAfter uuid.UUID
	redisCursor uint64
	batchSize   int
}

func NewDemandRecoveryService(rideRepo ports.RideRepository, h3 ports.H3CellCalculator, demandStore ports.CellDemandStore, log *zap.Logger) *DemandRecoveryService {
	return &DemandRecoveryService{rideRepo: rideRepo, h3: h3, demandStore: demandStore, log: log, batchSize: 100}
}

func (s *DemandRecoveryService) SetBatchSize(size int) {
	if size > 0 && size <= 1000 {
		s.batchSize = size
	}
}

// RebuildDemand processes one bounded PostgreSQL page and one bounded Redis
// registry page. Cursors advance only after successful projection, so crashes
// and errors replay idempotent work on the next run.
func (s *DemandRecoveryService) RebuildDemand(ctx context.Context) (DemandRecoveryResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := time.Now()
	pager, ok := s.rideRepo.(activeRidePager)
	if !ok {
		return DemandRecoveryResult{}, errors.New("ride repository does not support bounded recovery")
	}
	page, err := pager.ListActiveRidePage(ctx, s.activeAfter, s.batchSize)
	if err != nil {
		return DemandRecoveryResult{}, fmt.Errorf("list active ride page: %w", err)
	}
	result := DemandRecoveryResult{}
	cellsTouched := make(map[string]struct{})
	for _, r := range page {
		cell, err := s.h3.CellForLocation(r.PickupLatitude, r.PickupLongitude)
		if err != nil {
			return DemandRecoveryResult{}, fmt.Errorf("derive demand cell for ride %s: %w", r.ID, err)
		}
		if _, err := s.demandStore.ProjectRideDemand(ctx, r.ID, r.Version, cell, true); err != nil {
			return DemandRecoveryResult{}, err
		}
		cellsTouched[cell] = struct{}{}
		s.activeAfter = r.ID
		result.TotalActiveRides++
	}
	if len(page) < s.batchSize {
		s.activeAfter = uuid.Nil
	}
	ids, next, err := s.demandStore.ScanDemandRides(ctx, s.redisCursor, int64(s.batchSize))
	if err != nil {
		return DemandRecoveryResult{}, err
	}
	for _, id := range ids {
		r, err := s.rideRepo.GetByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			if err := s.demandStore.RemoveMissingRide(ctx, id); err != nil {
				return DemandRecoveryResult{}, err
			}
			continue
		}
		if err != nil {
			return DemandRecoveryResult{}, fmt.Errorf("load demand ride %s: %w", id, err)
		}
		active := r.Status == ride.StatusRequested || r.Status == ride.StatusMatching
		cell := ""
		if active {
			cell, err = s.h3.CellForLocation(r.PickupLatitude, r.PickupLongitude)
			if err != nil {
				return DemandRecoveryResult{}, fmt.Errorf("derive demand cell for ride %s: %w", id, err)
			}
		}
		if _, err := s.demandStore.ProjectRideDemand(ctx, id, r.Version, cell, active); err != nil {
			return DemandRecoveryResult{}, err
		}
		if active {
			cellsTouched[cell] = struct{}{}
		}
	}
	s.redisCursor = next
	result.More = len(page) == s.batchSize
	result.TotalCells = len(cellsTouched)
	result.Duration = time.Since(start)
	return result, nil
}
