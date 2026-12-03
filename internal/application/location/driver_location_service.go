package location

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/config"
	domainlocation "github.com/ashadashraf/ride-hail-app/internal/domain/location"
	appgeo "github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/google/uuid"
)

// DriverLocationService is the single live GPS write path for HTTP and WebSocket.
type DriverLocationService struct {
	driverCache *redis.DriverCache
	h3          *appgeo.H3Service
	cfg         *config.Config
}

func NewDriverLocationService(driverCache *redis.DriverCache, h3 *appgeo.H3Service, cfg *config.Config) *DriverLocationService {
	return &DriverLocationService{driverCache: driverCache, h3: h3, cfg: cfg}
}

func (s *DriverLocationService) ProcessLocation(ctx context.Context, transport string, driverID uuid.UUID, session redis.DriverSession, lat, lng, accuracy, speed, bearing float64, seq int64) error {
	started := time.Now()
	outcome := "redis_failure"
	defer func() {
		observability.DriverLocationUpdatesTotal.WithLabelValues(transport, outcome).Inc()
		observability.DriverLocationUpdateDurationSeconds.WithLabelValues(transport).Observe(time.Since(started).Seconds())
	}()
	if !(domainlocation.Coordinate{Lat: lat, Lng: lng}).IsValid() {
		outcome = "invalid_coordinates"
		return ErrInvalidCoordinates
	}
	if s.cfg == nil || accuracy <= 0 || accuracy > s.cfg.Realtime.MaxLocationAccuracyMeters {
		outcome = "bad_accuracy"
		return ErrBadAccuracy
	}
	if math.IsNaN(accuracy) || math.IsInf(accuracy, 0) || math.IsNaN(speed) || math.IsInf(speed, 0) || speed < 0 || math.IsNaN(bearing) || math.IsInf(bearing, 0) || bearing < 0 || bearing >= 360 {
		outcome = "invalid_motion"
		return ErrInvalidMotion
	}
	if seq <= 0 || seq > 9007199254740991 {
		outcome = "invalid_sequence"
		return ErrInvalidSequence
	}
	cell := ""
	if s.cfg.H3.Enabled {
		var err error
		cell, err = s.h3.CellForLocation(lat, lng)
		if err != nil {
			outcome = "h3_error"
			return fmt.Errorf("calculate H3 cell: %w", err)
		}
	}
	ttl := s.cfg.H3.DriverCellTTLSeconds
	if ttl <= 0 {
		ttl = 90
	}
	result, err := s.driverCache.ApplyLocation(ctx, driverID, session, seq, lat, lng, accuracy, speed, bearing, cell, ttl)
	if err != nil {
		if errors.Is(err, redis.ErrLocationStorageUnavailable) {
			outcome = "redis_unavailable"
		}
		if errors.Is(err, redis.ErrLocationConsistency) {
			outcome = "consistency_error"
		}
		return err
	}
	switch result {
	case redis.LocationAccepted:
		outcome = "accepted"
		return nil
	case redis.LocationDuplicate:
		outcome = "duplicate"
		return ErrDuplicateSequence
	case redis.LocationStale:
		outcome = "stale"
		return ErrStaleSequence
	case redis.LocationObsoleteSession:
		outcome = "obsolete_session"
		return ErrObsoleteSession
	case redis.LocationIneligible:
		outcome = "ineligible"
		return ErrIneligibleDriver
	default:
		outcome = "consistency_error"
		return fmt.Errorf("unexpected location result: %d", result)
	}
}

// A status transition does not supply a fresh, ordered GPS packet. The next
// authenticated update establishes the spatial position.
func (s *DriverLocationService) MarkAvailable(ctx context.Context, driverID uuid.UUID, revision int64) error {
	_, err := s.driverCache.ApplyStatus(ctx, driverID, "ONLINE", revision)
	return err
}
