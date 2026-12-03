package location

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/driver"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type RecoveryResult struct {
	TotalDrivers    int
	RestoredDrivers int
	SkippedDrivers  int
	CellUpdates     int
	Duration        time.Duration
	More            bool
}

type driverStatusPager interface {
	ListDriverStatusPage(context.Context, uuid.UUID, int) ([]*driver.Driver, error)
}

type H3RecoveryService struct {
	driverRepo ports.DriverRepository
	h3         ports.H3CellCalculator
	spatial    ports.SpatialRecoveryStore
	log        *zap.Logger
	mu         sync.Mutex
	after      uuid.UUID
	batchSize  int
}

func NewH3RecoveryService(repo ports.DriverRepository, h3 ports.H3CellCalculator, spatial ports.SpatialRecoveryStore, log *zap.Logger) *H3RecoveryService {
	return &H3RecoveryService{driverRepo: repo, h3: h3, spatial: spatial, log: log, batchSize: 100}
}

func (s *H3RecoveryService) SetBatchSize(size int) {
	if size > 0 && size <= 1000 {
		s.batchSize = size
	}
}

// RebuildIndex repairs one bounded page. The Redis mutation verifies the exact
// accepted session/sequence snapshot and the PostgreSQL status revision.
func (s *H3RecoveryService) RebuildIndex(ctx context.Context) (RecoveryResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := time.Now()
	pager, ok := s.driverRepo.(driverStatusPager)
	if !ok {
		return RecoveryResult{}, errors.New("driver repository does not support bounded recovery")
	}
	page, err := pager.ListDriverStatusPage(ctx, s.after, s.batchSize)
	if err != nil {
		return RecoveryResult{}, fmt.Errorf("list driver recovery page: %w", err)
	}
	result := RecoveryResult{}
	for _, d := range page {
		result.TotalDrivers++
		if d.Status != driver.StatusOnline {
			if _, err := s.spatial.ApplyStatus(ctx, d.ID, string(d.Status), d.StatusRevision); err != nil {
				return RecoveryResult{}, fmt.Errorf("project driver %s status: %w", d.ID, err)
			}
			result.SkippedDrivers++
			s.after = d.ID
			continue
		}
		ready, err := s.spatial.EnsureOnline(ctx, d.ID, d.StatusRevision)
		if err != nil {
			return RecoveryResult{}, fmt.Errorf("project online driver %s: %w", d.ID, err)
		}
		if !ready {
			result.SkippedDrivers++
			s.after = d.ID
			continue
		}
		snapshot, valid, err := s.spatial.ReadAcceptedLocation(ctx, d.ID)
		if err != nil {
			return RecoveryResult{}, fmt.Errorf("read accepted location for %s: %w", d.ID, err)
		}
		if !valid || snapshot.StatusRevision != d.StatusRevision {
			result.SkippedDrivers++
			s.after = d.ID
			continue
		}
		cell, err := s.h3.CellForLocation(snapshot.Latitude, snapshot.Longitude)
		if err != nil {
			return RecoveryResult{}, fmt.Errorf("derive accepted location cell for %s: %w", d.ID, err)
		}
		repaired, err := s.spatial.RepairAcceptedLocation(ctx, d.ID, snapshot, cell)
		if err != nil {
			return RecoveryResult{}, fmt.Errorf("repair spatial projection for %s: %w", d.ID, err)
		}
		if repaired {
			result.RestoredDrivers++
			result.CellUpdates++
		} else {
			result.SkippedDrivers++
		}
		s.after = d.ID
	}
	if len(page) < s.batchSize {
		s.after = uuid.Nil
	}
	_, err = s.spatial.SweepSpatialPage(ctx, int64(s.batchSize))
	if err != nil {
		return RecoveryResult{}, fmt.Errorf("sweep spatial orphans: %w", err)
	}
	result.More = len(page) == s.batchSize
	result.Duration = time.Since(start)
	return result, nil
}
