package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/driver"
	"github.com/ashadashraf/ride-hail-app/internal/domain/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

// AdvanceRide serializes ride -> driver -> outbox. It does not apply the
// unsuccessful-matching deadline to an already accepted trip. Redis is not
// required to commit a lifecycle command; durable events/reconciliation project it.
func (s *RideService) AdvanceRide(ctx context.Context, rideID, driverID uuid.UUID, next ride.Status) (*ride.Ride, error) {
	var result *ride.Ride
	err := s.txManager.WithinTx(ctx, func(tx *sql.Tx) error {
		r, err := s.rideRepo.GetByIDForUpdateTx(ctx, tx, rideID)
		if err != nil {
			return fmt.Errorf("lock lifecycle ride: %w", err)
		}
		if p, ok := ports.PrincipalFromContext(ctx); ok {
			if s.authorizer == nil || p.DriverID != driverID {
				return ports.ErrForbidden
			}
			if err := s.authorizer.AuthorizeTx(ctx, tx, p, true, false); err != nil {
				return err
			}
		}
		changed, err := r.AdvanceAssigned(driverID, next)
		if err != nil {
			return err
		}
		result = r
		if !changed {
			return nil
		} // In particular, old completion never touches driver.
		var availabilityEvent events.Event
		if next == ride.StatusCompleted {
			d, err := s.driverRepo.GetByIDTx(ctx, tx, driverID)
			if err != nil {
				return fmt.Errorf("lock completing driver: %w", err)
			}
			// OFFLINE is explicit unavailability and wins over completion. BUSY
			// returns to durable ONLINE intent, but no location is synthesized.
			if d.Status == driver.StatusBusy {
				d.GoOnline()
				if err := s.driverRepo.SaveTx(ctx, tx, d); err != nil {
					return fmt.Errorf("save completing driver: %w", err)
				}
				availabilityEvent = events.DriverOnlineEvent{DriverID: driverID}
			}
		}
		if err := s.rideRepo.SaveTx(ctx, tx, r); err != nil {
			return fmt.Errorf("save lifecycle ride: %w", err)
		}
		if err := s.emitLifecycleEvent(ctx, tx, rideID, events.RideLifecycleEvent{RideID: rideID, DriverID: driverID, Status: string(next)}); err != nil {
			return err
		}
		if availabilityEvent != nil {
			return s.emitLifecycleEvent(ctx, tx, driverID, availabilityEvent)
		}
		return nil
	})
	if err != nil {
		return nil, err
	} // Unknown commit is retried through state, never compensated.
	return result, nil
}

func (s *RideService) emitLifecycleEvent(ctx context.Context, tx *sql.Tx, aggregate uuid.UUID, event events.Event) error {
	e := appevents.Envelope{ID: uuid.NewString(), Type: event.Name(), Aggregate: aggregate.String(), Data: event, Occurred: time.Now()}
	payload, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("encode lifecycle event: %w", err)
	}
	if err := s.outboxRepo.Insert(ctx, tx, outbox.NewEvent(aggregate, e.Type, payload)); err != nil {
		return fmt.Errorf("insert lifecycle event: %w", err)
	}
	return nil
}
