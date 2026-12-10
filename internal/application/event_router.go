package application

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/application/demand"
	applicationdriver "github.com/ashadashraf/ride-hail-app/internal/application/driver"
	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/application/matching"
	domaindriver "github.com/ashadashraf/ride-hail-app/internal/domain/driver"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.uber.org/zap"
)

type EventRouter struct {
	txManager          ports.TransactionManager
	processedEventRepo processedEventRepository

	rideService           *RideService
	matchingEngine        *MatchingEngine
	driverOfferHandler    *matching.DriverOfferHandler
	driverResponseService *applicationdriver.DriverResponseService
	driverMetricsService  *applicationdriver.DriverMetricsService

	driverRepo    ports.DriverRepository
	driverCache   driverStatusProjection
	demandService *demand.DemandService
	driverLocker  interface {
		ForceRelease(ctx context.Context, driverID uuid.UUID) error
	}

	logger *zap.Logger
}

type processedEventRepository interface {
	IsProcessed(context.Context, uuid.UUID, string) (bool, error)
	InsertIfNotExists(context.Context, uuid.UUID, string) (bool, error)
	InsertIfNotExistsTx(context.Context, *sql.Tx, uuid.UUID, string) (bool, error)
}

type driverStatusProjection interface {
	ApplyStatus(context.Context, uuid.UUID, string, int64) (bool, error)
	AddPushToken(context.Context, uuid.UUID, string) error
}

func NewEventRouter(
	txManager ports.TransactionManager,
	processedEventRepo processedEventRepository,
	rideService *RideService,
	matchingEngine *MatchingEngine,
	driverOfferHandler *matching.DriverOfferHandler,
	driverResponseService *applicationdriver.DriverResponseService,
	driverMetricsService *applicationdriver.DriverMetricsService,
	driverRepo ports.DriverRepository,
	driverCache driverStatusProjection,
	demandService *demand.DemandService,
	driverLocker interface {
		ForceRelease(ctx context.Context, driverID uuid.UUID) error
	},
	logger *zap.Logger,
) *EventRouter {
	return &EventRouter{
		txManager:             txManager,
		processedEventRepo:    processedEventRepo,
		rideService:           rideService,
		matchingEngine:        matchingEngine,
		driverOfferHandler:    driverOfferHandler,
		driverResponseService: driverResponseService,
		driverMetricsService:  driverMetricsService,
		driverRepo:            driverRepo,
		driverCache:           driverCache,
		demandService:         demandService,
		driverLocker:          driverLocker,
		logger:                logger,
	}
}

var eventRouterTracer = otel.Tracer("application.event_router")

func (r *EventRouter) Handle(ctx context.Context, envelope appevents.Envelope) error {
	ctx, span := eventRouterTracer.Start(ctx, "EventRouter.Handle")
	defer span.End()

	span.SetAttributes(
		attribute.String("event.id", envelope.ID),
		attribute.String("event.type", envelope.Type),
		attribute.String("event.aggregate", envelope.Aggregate),
	)

	fail := func(err error, result string) error {
		span.RecordError(err)
		span.SetAttributes(attribute.String("event_router.result", result))
		span.SetStatus(codes.Error, result)
		return err
	}

	if envelope.ID == "" {
		return fail(appevents.Permanent(errors.New("event id is required")), "missing_event_id")
	}

	if envelope.Type == "" {
		return fail(appevents.Permanent(errors.New("event type is required")), "missing_event_type")
	}
	if _, err := uuid.Parse(envelope.ID); err != nil {
		return fail(appevents.Permanent(fmt.Errorf("invalid event id: %w", err)), "invalid_event_id")
	}
	switch envelope.Type {
	case "ride.requested", "matching.started", "matching.retry",
		"driver.accepted", "driver.rejected",
		"ride.accepted", "ride.matching_failed", "driver.online", "driver.offline", "driver.offered",
		"ride.arrived", "ride.started", "ride.completed",
		"driver.offer.acked", "driver.rejected.processed", "driver.timeout.processed",
		"driver.push_token.updated":
	default:
		return fail(appevents.Permanent(fmt.Errorf("unsupported event type %q", envelope.Type)), "unsupported_event_type")
	}

	if envelope.Type == "ride.accepted" {
		if err := r.markAcceptedDriverUnavailable(ctx, envelope); err != nil {
			return fail(err, "accepted_driver_supply_update_failed")
		}
	}

	var err error

	switch envelope.Type {
	case "ride.requested", "matching.started", "matching.retry",
		"driver.accepted", "driver.rejected":

		span.SetAttributes(attribute.Bool("event.transactional", true))
		err = r.handleTransactional(ctx, envelope)

	default:
		span.SetAttributes(attribute.Bool("event.transactional", false))
		err = r.handleSideEffect(ctx, envelope)
	}

	if err != nil {
		return fail(err, "handler_error")
	}

	if envelope.Type == "ride.requested" || envelope.Type == "ride.accepted" || envelope.Type == "ride.matching_failed" || envelope.Type == "ride.completed" {
		if err := demand.ProcessProjection(ctx, envelope, r.demandService, r.processedEventRepo); err != nil {
			return fail(err, "demand_projection_failed")
		}
	}

	span.SetAttributes(attribute.String("event_router.result", "success"))
	span.SetStatus(codes.Ok, "success")
	return nil
}

func (r *EventRouter) markAcceptedDriverUnavailable(
	ctx context.Context,
	envelope appevents.Envelope,
) error {
	var data struct {
		DriverID string `json:"driver_id"`
	}
	if err := decodeEventData(envelope, &data); err != nil {
		return fmt.Errorf("decode accepted driver supply payload: %w", err)
	}
	driverID, err := parseUUID(data.DriverID, "driver_id")
	if err != nil {
		return err
	}
	current, err := r.driverRepo.GetByID(ctx, driverID)
	if err != nil {
		return err
	}
	if current.Status != domaindriver.StatusBusy {
		return nil
	}
	if _, err := r.driverCache.ApplyStatus(ctx, driverID, "BUSY", current.StatusRevision); err != nil {
		return fmt.Errorf("mark accepted driver busy in Redis: %w", err)
	}
	return nil
}

func (r *EventRouter) handleTransactional(
	ctx context.Context,
	envelope appevents.Envelope,
) error {
	started := time.Now()
	defer func() {
		observability.EventTransactionDurationSeconds.WithLabelValues(envelope.Type).Observe(time.Since(started).Seconds())
	}()
	ctx, span := eventRouterTracer.Start(ctx, "EventRouter.handleTransactional")
	defer span.End()

	span.SetAttributes(
		attribute.String("event.id", envelope.ID),
		attribute.String("event.type", envelope.Type),
	)

	var cleanup []func(context.Context)
	ctx = context.WithValue(ctx, reservationCleanupKey{}, &cleanup)
	err := r.txManager.WithinTx(ctx, func(tx *sql.Tx) error {

		eventID, err := uuid.Parse(envelope.ID)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "invalid_event_id")
			return err
		}

		processed, err := r.processedEventRepo.InsertIfNotExistsTx(
			ctx,
			tx,
			eventID,
			"matching-service",
		)
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "idempotency_check_failed")
			return err
		}

		if !processed {
			span.SetAttributes(attribute.Bool("event.duplicate", true))
			span.SetStatus(codes.Ok, "duplicate skipped")

			r.logger.Info(
				"duplicate event skipped",
				zap.String("event_id", envelope.ID),
				zap.String("event_type", envelope.Type),
			)
			return nil
		}

		span.SetAttributes(attribute.Bool("event.duplicate", false))

		if err := r.dispatchTransactional(ctx, tx, envelope); err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, "transactional_dispatch_failed")
			return err
		}

		span.SetStatus(codes.Ok, "transactional processed")
		return nil
	})
	if err != nil && !errors.Is(err, ports.ErrTransactionOutcomeUnknown) {
		cleanupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
		defer cancel()
		for _, release := range cleanup {
			release(cleanupCtx)
		}
	}
	return err
}

func (r *EventRouter) dispatchTransactional(
	ctx context.Context,
	tx *sql.Tx,
	envelope appevents.Envelope,
) error {
	switch envelope.Type {
	case "ride.requested":
		var data struct {
			RideID string `json:"ride_id"`
		}
		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		rideID, err := parseUUID(data.RideID, "ride_id")
		if err != nil {
			return err
		}

		return r.rideService.StartMatchingTx(ctx, tx, rideID)

	case "matching.started", "matching.retry":
		var data struct {
			RideID             string `json:"ride_id"`
			MatchingGeneration int    `json:"matching_generation"`
		}
		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		rideID, err := parseUUID(data.RideID, "ride_id")
		if err != nil {
			return err
		}

		if envelope.Type == "matching.retry" {
			if data.MatchingGeneration <= 0 {
				return appevents.Permanent(errors.New("matching retry generation must be positive"))
			}
			return r.matchingEngine.HandleMatchingStarted(ctx, tx, rideID, data.MatchingGeneration)
		}
		return r.matchingEngine.HandleMatchingStarted(ctx, tx, rideID)

	case "driver.accepted":
		var data driverRideEventData
		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		rideID, driverID, err := parseRideDriverIDs(data)
		if err != nil {
			return err
		}

		if err := r.driverResponseService.HandleDriverAccepted(ctx, tx, rideID, driverID); err != nil {
			return err
		}

		observability.DriverResponsesTotal.WithLabelValues("accepted").Inc()

		return r.driverMetricsService.HandleDriverAccepted(ctx, envelope, driverID)

	case "driver.rejected":
		var data driverRideEventData
		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		rideID, driverID, err := parseRideDriverIDs(data)
		if err != nil {
			return err
		}

		return r.driverResponseService.HandleDriverRejected(ctx, tx, rideID, driverID)

	default:
		return nil
	}
}

func (r *EventRouter) handleSideEffect(
	ctx context.Context,
	envelope appevents.Envelope,
) error {
	ctx, span := eventRouterTracer.Start(ctx, "EventRouter.handleSideEffect")
	defer span.End()

	span.SetAttributes(
		attribute.String("event.id", envelope.ID),
		attribute.String("event.type", envelope.Type),
	)

	eventID, err := uuid.Parse(envelope.ID)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "invalid_event_id")
		return err
	}

	processed, err := r.processedEventRepo.IsProcessed(
		ctx,
		eventID,
		"matching-service",
	)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "idempotency_check_failed")
		return err
	}

	if processed {
		span.SetAttributes(attribute.Bool("event.duplicate", true))
		span.SetStatus(codes.Ok, "duplicate skipped")

		r.logger.Info(
			"duplicate event skipped",
			zap.String("event_id", envelope.ID),
			zap.String("event_type", envelope.Type),
		)
		return nil
	}

	span.SetAttributes(attribute.Bool("event.duplicate", false))

	err = r.dispatchSideEffect(ctx, envelope)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "side_effect_dispatch_failed")
		return err
	}
	if _, err := r.processedEventRepo.InsertIfNotExists(ctx, eventID, "matching-service"); err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "idempotency_record_failed")
		return err
	}

	span.SetStatus(codes.Ok, "side effect processed")
	return nil
}

func (r *EventRouter) dispatchSideEffect(
	ctx context.Context,
	envelope appevents.Envelope,
) error {
	switch envelope.Type {
	case "ride.accepted", "ride.matching_failed", "ride.arrived", "ride.started", "ride.completed":
		return nil

	case "driver.online":
		var data struct {
			DriverID string  `json:"driver_id"`
			Lat      float64 `json:"lat"`
			Lng      float64 `json:"lng"`
		}
		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		driverID, err := parseUUID(data.DriverID, "driver_id")
		if err != nil {
			return err
		}

		current, err := r.driverRepo.GetByID(ctx, driverID)
		if err != nil {
			return err
		}
		if current.Status != domaindriver.StatusOnline {
			return nil
		}
		_, err = r.driverCache.ApplyStatus(ctx, driverID, "ONLINE", current.StatusRevision)
		return err

	case "driver.offline":
		var data struct {
			DriverID string `json:"driver_id"`
			Reason   string `json:"reason"`
		}
		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		driverID, err := parseUUID(data.DriverID, "driver_id")
		if err != nil {
			return err
		}

		current, err := r.driverRepo.GetByID(ctx, driverID)
		if err != nil {
			return err
		}
		if current.Status != domaindriver.StatusOffline {
			return nil
		}
		if _, err := r.driverCache.ApplyStatus(ctx, driverID, "OFFLINE", current.StatusRevision); err != nil {
			return err
		}

		// Offline delivery is replayable and can race a newer reservation.
		// TTL reclaims advisory reservations; never delete an unknown owner.
		return nil

	case "driver.offered":
		var data struct {
			RideID         string `json:"ride_id"`
			DriverID       string `json:"driver_id"`
			OfferTimeoutMs int64  `json:"offer_timeout_ms"`
		}

		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		rideID, driverID, err := parseRideDriverIDs(driverRideEventData{
			RideID:   data.RideID,
			DriverID: data.DriverID,
		})
		if err != nil {
			return err
		}

		timeout := time.Duration(data.OfferTimeoutMs) * time.Millisecond

		if err := r.driverOfferHandler.HandleDriverOffered(ctx, rideID, driverID, timeout); err != nil {
			return err
		}

		return r.driverMetricsService.HandleDriverOffered(ctx, envelope, driverID)

	case "driver.offer.acked":
		var data struct {
			DriverID string `json:"driver_id"`
		}
		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		driverID, err := parseUUID(data.DriverID, "driver_id")
		if err != nil {
			return err
		}

		return r.driverMetricsService.HandleDriverOfferAcked(ctx, envelope, driverID)

	case "driver.rejected.processed":
		var data driverRideEventData
		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		_, driverID, err := parseRideDriverIDs(data)
		if err != nil {
			return err
		}

		observability.DriverResponsesTotal.WithLabelValues("rejected").Inc()

		return r.driverMetricsService.HandleDriverRejected(ctx, envelope, driverID)

	case "driver.timeout.processed":
		var data struct {
			DriverID string `json:"driver_id"`
		}
		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		driverID, err := parseUUID(data.DriverID, "driver_id")
		if err != nil {
			return err
		}

		observability.DriverTimeoutsTotal.WithLabelValues("deadline_expired").Inc()

		return r.driverMetricsService.HandleDriverTimeout(ctx, envelope, driverID)

	case "driver.push_token.updated":
		var data struct {
			DriverID string `json:"driver_id"`
			Token    string `json:"token"`
		}
		if err := decodeEventData(envelope, &data); err != nil {
			return err
		}

		driverID, err := parseUUID(data.DriverID, "driver_id")
		if err != nil {
			return err
		}

		return r.driverCache.AddPushToken(ctx, driverID, data.Token)

	default:
		return appevents.Permanent(fmt.Errorf("unsupported event type %q", envelope.Type))
	}
}
