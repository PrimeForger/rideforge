package driver

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/events"
	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.uber.org/zap"
)

type DriverResponseService struct {
	rideRepo      ports.RideRepository
	driverRepo    ports.DriverRepository
	locker        ports.DriverLocker
	outboxRepo    ports.OutboxRepository
	geography     ports.GeographicResolver
	servicePolicy ports.ServiceAreaPolicy
	authorization ports.DriverOperatingAuthorization
	logger        *zap.Logger
}

func NewDriverResponseService(
	rideRepo ports.RideRepository,
	driverRepo ports.DriverRepository,
	locker ports.DriverLocker,
	outboxRepo ports.OutboxRepository,
	geography ports.GeographicResolver,
	servicePolicy ports.ServiceAreaPolicy,
	authorization ports.DriverOperatingAuthorization,
	logger *zap.Logger,
) *DriverResponseService {
	return &DriverResponseService{
		rideRepo:      rideRepo,
		driverRepo:    driverRepo,
		locker:        locker,
		outboxRepo:    outboxRepo,
		geography:     geography,
		servicePolicy: servicePolicy,
		authorization: authorization,
		logger:        logger,
	}
}

var driverResponseTracer = otel.Tracer("application.driver_response")

func (s *DriverResponseService) HandleDriverAccepted(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
	driverID uuid.UUID,
) error {
	start := time.Now()
	accResult := "accepted"

	ctx, span := driverResponseTracer.Start(ctx, "dispatch.acceptance")
	defer func() {
		observability.DispatchAcceptanceDurationSeconds.WithLabelValues(accResult).Observe(time.Since(start).Seconds())
		span.End()
	}()

	span.SetAttributes(
		attribute.String("ride.id", rideID.String()),
		attribute.String("driver.id", driverID.String()),
	)

	fail := func(err error, status string) error {
		accResult = "error"
		span.RecordError(err)
		span.SetAttributes(attribute.String("driver_response.result", status))
		span.SetStatus(codes.Error, status)
		return err
	}

	s.logger.Info("driver accepted ride",
		zap.String("ride_id", rideID.String()),
		zap.String("driver_id", driverID.String()),
	)

	r, err := s.rideRepo.GetByIDForUpdateTx(ctx, tx, rideID)
	if err != nil {
		s.logger.Error("failed to fetch ride for driver acceptance",
			zap.String("ride_id", rideID.String()),
			zap.String("driver_id", driverID.String()),
			zap.Error(err),
		)
		return fail(err, "ride_fetch_failed")
	}

	span.SetAttributes(attribute.String("ride.status", string(r.Status)))

	// An already committed assignment is idempotent only for its winning driver.
	if r.Status == ride.StatusAccepted {
		if r.DriverID != driverID {
			return fail(ports.ErrRideAlreadyAssigned, "ride_already_assigned")
		}
		span.SetAttributes(attribute.String("driver_response.result", "already_accepted"))
		span.SetStatus(codes.Ok, "already accepted")

		s.logger.Warn("driver acceptance ignored because ride already accepted",
			zap.String("ride_id", rideID.String()),
			zap.String("driver_id", driverID.String()),
		)
		return nil
	}

	if r.Status != ride.StatusMatching {
		err := ports.ErrRideNotMatchable

		s.logger.Warn("driver acceptance rejected because ride is not matching",
			zap.String("ride_id", rideID.String()),
			zap.String("driver_id", driverID.String()),
			zap.String("ride_status", string(r.Status)),
		)
		return fail(err, "ride_not_matching")
	}

	// Mark this offer accepted.
	if err := s.driverRepo.MarkDriverAcceptedTx(
		ctx,
		tx,
		rideID,
		driverID,
	); err != nil {
		s.logger.Error("failed to mark driver offer accepted",
			zap.String("ride_id", rideID.String()),
			zap.String("driver_id", driverID.String()),
			zap.Error(err),
		)
		return fail(err, "mark_offer_accepted_failed")
	}

	// Get other active offered drivers before expiring them.
	otherDrivers, err := s.driverRepo.GetActiveOfferDriversTx(ctx, tx, rideID, driverID)
	if err != nil {
		return fail(err, "active_offer_fetch_failed")
	}

	span.SetAttributes(attribute.Int("driver_response.other_offer_count", len(otherDrivers)))

	if err := r.AssignDriver(driverID); err != nil {
		return fail(err, "assign_driver_failed")
	}

	// Winner becomes BUSY.
	if err := s.driverRepo.MarkDriverBusyTx(ctx, tx, driverID); err != nil {
		return fail(err, "mark_driver_busy_failed")
	}
	if s.geography == nil || s.servicePolicy == nil || s.authorization == nil {
		return fail(ports.ErrGeographyUnresolved, "geography_unconfigured")
	}
	rideGeo, err := s.geography.GetRideGeographyTx(ctx, tx, rideID)
	if err != nil {
		return fail(err, "ride_geography_failed")
	}
	if err := s.servicePolicy.ValidateRouteTx(ctx, tx, rideGeo); err != nil {
		return fail(err, "ride_serviceability_failed")
	}
	if err := s.authorization.CheckDriverTx(ctx, tx, rideGeo, driverID); err != nil {
		return fail(err, "driver_authorization_failed")
	}

	if err := s.rideRepo.SaveTx(ctx, tx, r); err != nil {
		return fail(err, "ride_save_failed")
	}

	// Expire loser offers.
	if err := s.driverRepo.ExpireOtherOffersTx(ctx, tx, rideID, driverID); err != nil {
		return fail(err, "expire_other_offers_failed")
	}

	releasedOtherDrivers := 0

	// Release other reserved drivers.
	for _, otherDriverID := range otherDrivers {
		owner, err := s.driverRepo.GetOfferReservationTx(ctx, tx, rideID, otherDriverID)
		if err != nil {
			return fail(err, "reservation_owner_fetch_failed")
		}
		ok, err := s.locker.Release(ctx, otherDriverID, owner)
		if err != nil {
			s.logger.Error("failed to release loser driver lock",
				zap.String("ride_id", rideID.String()),
				zap.String("driver_id", otherDriverID.String()),
				zap.Error(err),
			)

			span.RecordError(err)
			continue
		}

		if !ok {
			s.logger.Warn("loser driver release skipped",
				zap.String("ride_id", rideID.String()),
				zap.String("driver_id", otherDriverID.String()),
			)
			continue
		}

		releasedOtherDrivers++
	}

	event := events.RideAcceptedEvent{
		RideID:   rideID,
		DriverID: driverID,
	}

	if err := s.insertOutboxEvent(ctx, tx, rideID, event); err != nil {
		return fail(err, "ride_accepted_outbox_failed")
	}

	span.SetAttributes(
		attribute.String("driver_response.result", "accepted"),
		attribute.Int("driver_response.expired_other_offers", len(otherDrivers)),
		attribute.Int("driver_response.released_other_drivers", releasedOtherDrivers),
	)
	span.SetStatus(codes.Ok, "accepted")

	s.logger.Info("ride accepted successfully",
		zap.String("ride_id", rideID.String()),
		zap.String("driver_id", driverID.String()),
		zap.Int("expired_other_offers", len(otherDrivers)),
	)

	return nil
}

func (s *DriverResponseService) HandleDriverRejected(
	ctx context.Context,
	tx *sql.Tx,
	rideID uuid.UUID,
	driverID uuid.UUID,
) error {
	start := time.Now()
	accResult := "rejected"

	ctx, span := driverResponseTracer.Start(ctx, "dispatch.acceptance")
	defer func() {
		observability.DispatchAcceptanceDurationSeconds.WithLabelValues(accResult).Observe(time.Since(start).Seconds())
		span.End()
	}()

	span.SetAttributes(
		attribute.String("ride.id", rideID.String()),
		attribute.String("driver.id", driverID.String()),
	)

	fail := func(err error, status string) error {
		accResult = "error"
		span.RecordError(err)
		span.SetAttributes(attribute.String("driver_response.result", status))
		span.SetStatus(codes.Error, status)
		return err
	}

	s.logger.Info("driver rejected ride",
		zap.String("ride_id", rideID.String()),
		zap.String("driver_id", driverID.String()),
	)

	// Check ride state
	r, err := s.rideRepo.GetByIDTx(ctx, tx, rideID)
	if err != nil {
		return fail(err, "ride_fetch_failed")
	}

	span.SetAttributes(attribute.String("ride.status", string(r.Status)))

	// If already accepted by another driver â†’ ignore
	if r.Status == ride.StatusAccepted {
		accResult = "already_accepted"
		span.SetAttributes(attribute.String("driver_response.result", "already_accepted"))
		span.SetStatus(codes.Ok, "already accepted")

		s.logger.Warn("driver rejection ignored because ride already accepted",
			zap.String("ride_id", rideID.String()),
			zap.String("driver_id", driverID.String()),
		)
		return nil
	}

	// Mark rejected
	if err := s.driverRepo.MarkDriverRejectedTx(ctx, tx, rideID, driverID); err != nil {
		return fail(err, "mark_offer_rejected_failed")
	}

	// Release driver lock
	owner, err := s.driverRepo.GetOfferReservationTx(ctx, tx, rideID, driverID)
	if err != nil {
		return fail(err, "reservation_owner_fetch_failed")
	}
	ok, err := s.locker.Release(ctx, driverID, owner)
	if err != nil {
		s.logger.Error("failed to release rejected driver lock",
			zap.String("ride_id", rideID.String()),
			zap.String("driver_id", driverID.String()),
			zap.Error(err),
		)
		span.RecordError(err)
	} else if !ok {
		s.logger.Warn("release skipped: driver not reserved for ride",
			zap.String("ride_id", rideID.String()),
			zap.String("driver_id", driverID.String()),
		)
	} else {
		span.SetAttributes(attribute.Bool("driver_response.lock_released", true))
	}

	// Emit processed event (NOT retry)
	event := events.DriverRejectedProcessedEvent{
		RideID:   rideID,
		DriverID: driverID,
	}

	if err := s.insertOutboxEvent(ctx, tx, rideID, event); err != nil {
		return fail(err, "driver_rejected_processed_outbox_failed")
	}

	span.SetAttributes(attribute.String("driver_response.result", "rejected"))
	span.SetStatus(codes.Ok, "rejected")

	return nil
}

func (s *DriverResponseService) insertOutboxEvent(
	ctx context.Context,
	tx *sql.Tx,
	aggregateID uuid.UUID,
	event events.Event,
) error {
	envelope := appevents.Envelope{
		ID:        uuid.NewString(),
		Type:      event.Name(),
		Aggregate: aggregateID.String(),
		Data:      event,
		Occurred:  time.Now(),
	}

	payload, err := json.Marshal(envelope)
	if err != nil {
		return err
	}

	return s.outboxRepo.Insert(ctx, tx,
		outbox.NewEvent(aggregateID, envelope.Type, payload),
	)
}
