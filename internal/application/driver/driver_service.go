package driver

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/application/location"
	"github.com/ashadashraf/ride-hail-app/internal/domain/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type DriverService struct {
	authorizer            ports.BusinessAuthorizer
	driverRepo            ports.DriverRepository
	txManager             ports.TransactionManager
	outboxRepo            ports.OutboxRepository
	driverLocationService *location.DriverLocationService
}

func (s *DriverService) SetAuthorizer(a ports.BusinessAuthorizer) { s.authorizer = a }

func NewDriverService(
	driverRepo ports.DriverRepository,
	txManager ports.TransactionManager,
	outboxRepo ports.OutboxRepository,
	driverLocationService *location.DriverLocationService,
) *DriverService {
	return &DriverService{
		driverRepo:            driverRepo,
		txManager:             txManager,
		outboxRepo:            outboxRepo,
		driverLocationService: driverLocationService,
	}
}

func (s *DriverService) GoOnline(
	ctx context.Context,
	driverID uuid.UUID,
	lat, lng float64,
) error {

	return s.txManager.WithinTx(ctx, func(tx *sql.Tx) error {

		driver, err := s.driverRepo.GetByIDTx(ctx, tx, driverID)
		if err != nil {
			return err
		}
		if p, ok := ports.PrincipalFromContext(ctx); ok {
			if s.authorizer == nil || p.DriverID != driverID {
				return ports.ErrForbidden
			}
			if err := s.authorizer.AuthorizeTx(ctx, tx, p, true, true); err != nil {
				return err
			}
		}

		active, err := s.driverRepo.HasActiveAssignmentTx(ctx, tx, driverID)
		if err != nil {
			return err
		}
		if active {
			return ports.ErrDriverUnavailable
		}
		driver.GoOnline()

		if err := s.driverRepo.SaveTx(ctx, tx, driver); err != nil {
			return err
		}

		// Emit event
		event := events.DriverOnlineEvent{
			DriverID: driverID,
			Lat:      &lat,
			Lng:      &lng,
		}

		return s.emitEvent(ctx, tx, driverID, event)
	})
}

func (s *DriverService) GoOffline(
	ctx context.Context,
	driverID uuid.UUID,
	reason string,
) error {

	return s.txManager.WithinTx(ctx, func(tx *sql.Tx) error {

		driver, err := s.driverRepo.GetByIDTx(ctx, tx, driverID)
		if err != nil {
			return err
		}
		if p, ok := ports.PrincipalFromContext(ctx); ok {
			if s.authorizer == nil || p.DriverID != driverID {
				return ports.ErrForbidden
			}
			if err := s.authorizer.AuthorizeTx(ctx, tx, p, true, false); err != nil {
				return err
			}
		}

		active, err := s.driverRepo.HasActiveAssignmentTx(ctx, tx, driverID)
		if err != nil {
			return fmt.Errorf("check active assignment before driver offline: %w", err)
		}
		if active {
			return ports.ErrDriverUnavailable
		}
		driver.GoOffline()

		if err := s.driverRepo.SaveTx(ctx, tx, driver); err != nil {
			return err
		}

		event := events.DriverOfflineEvent{
			DriverID: driverID,
			Reason:   reason,
		}

		return s.emitEvent(ctx, tx, driverID, event)
	})
}

// GoOfflineIfOnline is used by concurrent heartbeat recovery workers. The
// conditional PostgreSQL update and event insertion share one transaction.
func (s *DriverService) GoOfflineIfOnline(ctx context.Context, driverID uuid.UUID, reason string) (bool, error) {
	changed := false
	err := s.txManager.WithinTx(ctx, func(tx *sql.Tx) error {
		var err error
		changed, err = s.driverRepo.MarkOfflineIfOnlineTx(ctx, tx, driverID)
		if err != nil || !changed {
			return err
		}
		return s.emitEvent(ctx, tx, driverID, events.DriverOfflineEvent{DriverID: driverID, Reason: reason})
	})
	return changed && err == nil, err
}

func (s *DriverService) UpdateLocation(
	ctx context.Context,
	driverID uuid.UUID,
	session redis.DriverSession,
	lat, lng, accuracy, speed, bearing float64,
	seq int64,
) error {

	return s.driverLocationService.ProcessLocation(ctx, "http", driverID, session, lat, lng, accuracy, speed, bearing, seq)
}

func (s *DriverService) emitEvent(
	ctx context.Context,
	tx *sql.Tx,
	driverID uuid.UUID,
	event events.Event,
) error {

	envelope := appevents.Envelope{
		ID:        uuid.NewString(),
		Type:      event.Name(),
		Aggregate: driverID.String(),
		Data:      event,
		Occurred:  time.Now(),
	}

	payload, err := json.Marshal(envelope)
	if err != nil {
		return err
	}

	return s.outboxRepo.Insert(ctx, tx,
		outbox.NewEvent(driverID, envelope.Type, payload),
	)
}
