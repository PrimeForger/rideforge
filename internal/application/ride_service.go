package application

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type RideService struct {
	authorizer ports.BusinessAuthorizer
	rideRepo   ports.RideRepository
	txManager  ports.TransactionManager
	outboxRepo ports.OutboxRepository
	resolver   ports.GeographicResolver
	policy     ports.ServiceAreaPolicy
	driverRepo ports.DriverRepository
}

func (s *RideService) SetAuthorizer(a ports.BusinessAuthorizer) { s.authorizer = a }

func NewRideService(
	rideRepo ports.RideRepository,
	txManager ports.TransactionManager,
	outboxRepo ports.OutboxRepository,
	resolver ports.GeographicResolver,
	policy ports.ServiceAreaPolicy,
	driverRepo ports.DriverRepository,
) *RideService {
	return &RideService{
		rideRepo:   rideRepo,
		txManager:  txManager,
		outboxRepo: outboxRepo,
		resolver:   resolver,
		policy:     policy,
		driverRepo: driverRepo,
	}
}

func (s *RideService) CreateRide(
	ctx context.Context,
	req CreateRideRequest,
) (uuid.UUID, error) {
	started := time.Now()
	outcome := "error"
	defer func() {
		observability.RideCreationDurationSeconds.WithLabelValues(outcome).Observe(time.Since(started).Seconds())
	}()
	if err := req.ValidateCoordinates(); err != nil {
		return uuid.Nil, err
	}
	if s.resolver == nil || s.policy == nil {
		return uuid.Nil, errors.New("geographic policy is not configured")
	}

	// 2. Create domain aggregate
	r := ride.NewRide(req.RiderID, *req.PickupLatitude, *req.PickupLongitude)

	err := s.txManager.WithinTx(ctx, func(tx *sql.Tx) error {
		if p, ok := ports.PrincipalFromContext(ctx); ok {
			if s.authorizer == nil {
				return ports.ErrForbidden
			}
			if p.RiderID != req.RiderID {
				return ports.ErrForbidden
			}
			if err := s.authorizer.AuthorizeTx(ctx, tx, p, false, false); err != nil {
				return err
			}
		}
		resolveStarted := time.Now()
		pickup, err := s.resolver.ResolveTx(ctx, tx, *req.PickupLatitude, *req.PickupLongitude)
		observability.GeographyResolutionDurationSeconds.WithLabelValues("pickup").Observe(time.Since(resolveStarted).Seconds())
		if err != nil {
			return err
		}
		if pickup.AreaID == uuid.Nil {
			return ports.ErrAreaUnsupported
		}
		resolveStarted = time.Now()
		destination, err := s.resolver.ResolveTx(ctx, tx, *req.DestinationLatitude, *req.DestinationLongitude)
		observability.GeographyResolutionDurationSeconds.WithLabelValues("destination").Observe(time.Since(resolveStarted).Seconds())
		if err != nil {
			return err
		}
		geography := ports.RideGeography{Pickup: pickup, Destination: destination,
			PickupLat: *req.PickupLatitude, PickupLng: *req.PickupLongitude,
			DestinationLat: *req.DestinationLatitude, DestinationLng: *req.DestinationLongitude}
		if err := s.policy.ValidateRouteTx(ctx, tx, geography); err != nil {
			return err
		}
		if err := s.rideRepo.InsertWithGeographyTx(ctx, tx, r, geography); err != nil {
			return err
		}

		// 4. Emit event
		domainEvent := events.RideRequestedEvent{
			RideID:          r.ID,
			PickupLatitude:  r.PickupLatitude,
			PickupLongitude: r.PickupLongitude,
		}

		envelope := appevents.Envelope{
			ID:        uuid.NewString(),
			Type:      domainEvent.Name(),
			Aggregate: r.ID.String(),
			Data:      domainEvent,
			Occurred:  time.Now(),
		}

		payload, err := json.Marshal(envelope)
		if err != nil {
			return err
		}

		outboxEvent := outbox.NewEvent(r.ID, envelope.Type, payload)

		return s.outboxRepo.Insert(ctx, tx, outboxEvent)
	})

	if err != nil {
		return uuid.Nil, err
	}

	outcome = "success"
	return r.ID, nil
}

func (s *RideService) StartMatchingTx(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
) error {

	r, err := s.rideRepo.GetByIDTx(ctx, tx, rideID)
	if err != nil {
		return err
	}
	// A delayed original request must not restart an accepted or terminal ride,
	// including a REQUESTED ride independently expired by the deadline worker.
	if r.Status != ride.StatusRequested {
		return nil
	}

	if err := r.StartMatching(); err != nil {
		return err
	}

	if err := s.rideRepo.SaveTx(ctx, tx, r); err != nil {
		return err
	}

	domainEvent := events.MatchingStartedEvent{
		RideID: rideID,
	}

	envelope := appevents.Envelope{
		ID:        uuid.NewString(),
		Type:      domainEvent.Name(),
		Aggregate: rideID.String(),
		Data:      domainEvent,
		Occurred:  time.Now(),
	}

	payload, _ := json.Marshal(envelope)

	return s.outboxRepo.Insert(ctx, tx,
		outbox.NewEvent(rideID, envelope.Type, payload),
	)
}
