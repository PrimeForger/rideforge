package realtime

import (
	"context"
	"errors"
	"log"
	"strconv"
	"sync"
	"time"

	applicationlocation "github.com/ashadashraf/ride-hail-app/internal/application/location"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 30 * time.Second
	pingPeriod     = 20 * time.Second
	maxMessageSize = 1024
	sendBufferSize = 256
)

type Client struct {
	driverID uuid.UUID
	session  redis.DriverSession
	conn     *websocket.Conn
	hub      *Hub

	geo         *redis.GeoService
	driverCache *redis.DriverCache
	registry    *redis.DriverSessionRegistry
	offers      ports.OfferDeliveryReader
	telemetry   ports.OfferDeliveryTelemetry

	driverLocationService *applicationlocation.DriverLocationService

	send            chan offerWrite
	locationResults chan OutgoingMessage
	done            chan struct{}
	closeOnce       sync.Once

	maxAccuracyMeters float64
	minLocationGap    time.Duration
	lastLocationAt    time.Time

	cfg *config.RealtimeConfig
}

type offerWrite struct {
	offer  ports.EligibleOffer
	result chan bool
}

func NewClient(
	driverID uuid.UUID,
	session redis.DriverSession,
	conn *websocket.Conn,
	hub *Hub,
	geo *redis.GeoService,
	driverCache *redis.DriverCache,
	registry *redis.DriverSessionRegistry,
	offers ports.OfferDeliveryReader,
	telemetry ports.OfferDeliveryTelemetry,
	driverLocationService *applicationlocation.DriverLocationService,
	cfg *config.RealtimeConfig,
) *Client {
	return &Client{
		driverID:              driverID,
		session:               session,
		conn:                  conn,
		hub:                   hub,
		geo:                   geo,
		driverCache:           driverCache,
		registry:              registry,
		offers:                offers,
		telemetry:             telemetry,
		driverLocationService: driverLocationService,
		send:                  make(chan offerWrite, sendBufferSize),
		locationResults:       make(chan OutgoingMessage, 32),
		done:                  make(chan struct{}),
		cfg:                   cfg,
		maxAccuracyMeters:     cfg.MaxLocationAccuracyMeters,
		minLocationGap:        time.Duration(cfg.MinLocationIntervalMs) * time.Millisecond,
	}
}

func (c *Client) Start(ctx context.Context) error {
	if err := c.registry.Register(ctx, c.driverID, c.session); err != nil {
		c.Close()
		return err
	}
	if err := c.registry.RegisterLocation(ctx, c.driverID, c.session); err != nil {
		_, _ = c.registry.Remove(ctx, c.driverID, c.session)
		c.Close()
		return err
	}
	_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
	if err := c.conn.WriteJSON(OutgoingMessage{Type: "driver.location.session", Data: map[string]string{
		"instance_id": c.session.InstanceID.String(), "session_id": c.session.SessionID.String(),
	}}); err != nil {
		_, _ = c.registry.Remove(ctx, c.driverID, c.session)
		_, _ = c.registry.RemoveLocation(ctx, c.driverID, c.session)
		c.Close()
		return err
	}
	c.hub.Register(c.driverID, c)
	go c.writePump(ctx)
	if err := c.recoverOffers(ctx); err != nil {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = c.registry.Remove(cleanupCtx, c.driverID, c.session)
		_, _ = c.registry.RemoveLocation(cleanupCtx, c.driverID, c.session)
		cancel()
		c.hub.Unregister(c.driverID, c)
		c.Close()
		return err
	}
	c.readPump(ctx)
	return nil
}

func (c *Client) Close() {
	c.closeOnce.Do(func() {
		close(c.done)
		_ = c.conn.Close()
	})
}

func (c *Client) SendOffer(ctx context.Context, offer ports.EligibleOffer) bool {
	write := offerWrite{offer: offer, result: make(chan bool, 1)}
	select {
	case <-c.done:
		return false
	default:
	}
	select {
	case c.send <- write:
	case <-ctx.Done():
		return false
	case <-c.done:
		return false
	default:
		return false
	}
	select {
	case ok := <-write.result:
		return ok
	case <-ctx.Done():
		return false
	case <-c.done:
		return false
	}
}

func (c *Client) recoverOffers(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	offers, err := c.offers.ListEligible(ctx, c.driverID, 32)
	if err != nil {
		return err
	}
	for _, offer := range offers {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if c.SendOffer(ctx, offer) {
			_ = c.telemetry.RecordWebSocketWrite(ctx, offer.RideID, c.driverID, offer.Generation)
			observability.OfferRouteEventsTotal.WithLabelValues("reconnect_recovered").Inc()
		}
	}
	return nil
}

func (c *Client) readPump(ctx context.Context) {
	defer func() {
		c.hub.Unregister(c.driverID, c)
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_, _ = c.registry.Remove(cleanupCtx, c.driverID, c.session)
		_, _ = c.registry.RemoveLocation(cleanupCtx, c.driverID, c.session)
		c.Close()
	}()

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		refreshCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		current, err := c.registry.Refresh(refreshCtx, c.driverID, c.session)
		if err != nil || !current {
			return errors.New("driver session is no longer current")
		}
		_, _ = c.registry.RefreshLocation(refreshCtx, c.driverID, c.session)
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		var msg IncomingMessage

		if err := c.conn.ReadJSON(&msg); err != nil {
			return
		}
		current, err := c.registry.Refresh(ctx, c.driverID, c.session)
		if err != nil || !current {
			return // old session or Redis outage; require a fresh connection
		}
		_, _ = c.registry.RefreshLocation(ctx, c.driverID, c.session)

		switch msg.Type {
		case "driver.location.updated":
			if err := c.handleLocation(ctx, msg); err != nil {
				log.Println("location update error:", err)
			}

		case "heartbeat":
			_ = c.driverCache.RefreshHeartbeat(ctx, c.driverID)

		case "ride.offer.ack":
			if err := c.handleOfferAck(ctx, msg); err != nil {
				log.Println("offer ack error:", err)
			}

		default:
			log.Println("unknown websocket message type:", msg.Type)
		}
	}
}

func (c *Client) writePump(ctx context.Context) {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		c.Close()
	}()

	for {
		select {
		case write, ok := <-c.send:
			if !ok {
				return
			}
			current, err := c.registry.Refresh(ctx, c.driverID, c.session)
			if err != nil || !current {
				write.result <- false
				return
			}
			offer, err := c.offers.GetEligible(ctx, write.offer.RideID, c.driverID)
			if err != nil || offer == nil || offer.Generation != write.offer.Generation {
				write.result <- false
				continue
			}
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			msg := OutgoingMessage{Type: "ride.offer.received", Data: map[string]string{
				"ride_id": offer.RideID.String(), "driver_id": c.driverID.String(),
				"matching_generation": strconv.Itoa(offer.Generation),
				"expires_at":          offer.ExpiresAt.UTC().Format(time.RFC3339Nano),
				"ack_required":        "true",
			}}
			if err := c.conn.WriteJSON(msg); err != nil {
				write.result <- false
				return
			}
			write.result <- true

		case msg := <-c.locationResults:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteJSON(msg); err != nil {
				return
			}

		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))

			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}

		case <-ctx.Done():
			return

		case <-c.done:
			return
		}
	}
}

func (c *Client) handleLocation(ctx context.Context, msg IncomingMessage) error {
	tracer := otel.Tracer("realtime.websocket")

	ctx, span := tracer.Start(ctx, "driver.location.updated")
	defer span.End()

	span.SetAttributes(
		attribute.String("driver.id", c.driverID.String()),
		attribute.Float64("location.accuracy", msg.Accuracy),
		attribute.Int64("location.seq", msg.Seq),
	)

	// Rate limiting
	if !c.lastLocationAt.IsZero() &&
		time.Since(c.lastLocationAt) < c.minLocationGap {

		span.SetAttributes(
			attribute.String("location.drop_reason", "rate_limited"),
		)

		span.SetStatus(codes.Ok, "dropped")
		return c.sendLocationResult(ctx, msg.Seq, "rate_limited")
	}

	err := c.driverLocationService.ProcessLocation(
		ctx,
		"websocket",
		c.driverID,
		c.session,
		msg.Lat,
		msg.Lng,
		msg.Accuracy,
		msg.Speed,
		msg.Bearing,
		msg.Seq,
	)

	switch {
	case errors.Is(err, applicationlocation.ErrInvalidCoordinates):
		span.SetAttributes(
			attribute.String("location.drop_reason", "invalid_coordinates"),
		)
		span.SetStatus(codes.Ok, "dropped")
		return c.sendLocationResult(ctx, msg.Seq, "invalid_coordinates")

	case errors.Is(err, applicationlocation.ErrBadAccuracy):
		span.SetAttributes(
			attribute.String("location.drop_reason", "bad_accuracy"),
		)
		span.SetStatus(codes.Ok, "dropped")
		return c.sendLocationResult(ctx, msg.Seq, "bad_accuracy")

	case errors.Is(err, applicationlocation.ErrInvalidSequence):
		span.SetAttributes(
			attribute.String("location.drop_reason", "invalid_sequence"),
		)
		span.SetStatus(codes.Ok, "dropped")
		return c.sendLocationResult(ctx, msg.Seq, "invalid_sequence")
	case errors.Is(err, applicationlocation.ErrInvalidMotion):
		span.SetStatus(codes.Ok, "invalid_motion")
		return c.sendLocationResult(ctx, msg.Seq, "invalid_motion")

	case errors.Is(err, applicationlocation.ErrStaleSequence):
		span.SetAttributes(
			attribute.String("location.drop_reason", "stale_sequence"),
		)
		span.SetStatus(codes.Ok, "dropped")
		return c.sendLocationResult(ctx, msg.Seq, "stale")
	case errors.Is(err, applicationlocation.ErrDuplicateSequence),
		errors.Is(err, applicationlocation.ErrObsoleteSession),
		errors.Is(err, applicationlocation.ErrIneligibleDriver):
		span.SetStatus(codes.Ok, "rejected")
		outcome := "duplicate"
		if errors.Is(err, applicationlocation.ErrObsoleteSession) {
			outcome = "obsolete_session"
		}
		if errors.Is(err, applicationlocation.ErrIneligibleDriver) {
			outcome = "ineligible"
		}
		return c.sendLocationResult(ctx, msg.Seq, outcome)

	case err != nil:
		// Unexpected infrastructure/system failure.
		// The child span already records the specific reason.
		span.RecordError(err)
		span.SetStatus(codes.Error, "processing_failed")
		outcome := "internal_error"
		if errors.Is(err, redis.ErrLocationStorageUnavailable) {
			outcome = "unavailable"
		}
		_ = c.sendLocationResult(ctx, msg.Seq, outcome)
		return err
	}

	c.lastLocationAt = time.Now()

	span.SetAttributes(
		attribute.Bool("location.accepted", true),
	)

	span.SetStatus(codes.Ok, "location_updated")

	return c.sendLocationResult(ctx, msg.Seq, "accepted")
}

func (c *Client) sendLocationResult(ctx context.Context, seq int64, outcome string) error {
	message := OutgoingMessage{Type: "driver.location.result", Data: map[string]any{"seq": seq, "outcome": outcome}}
	select {
	case c.locationResults <- message:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-c.done:
		return errors.New("driver connection closed")
	}
}

func (c *Client) handleOfferAck(ctx context.Context, msg IncomingMessage) error {
	rideID, err := uuid.Parse(msg.RideID)
	if err != nil {
		return nil
	}

	driverID, err := uuid.Parse(msg.DriverID)
	if err != nil {
		return nil
	}

	if driverID != c.driverID {
		return nil
	}

	offer, err := c.offers.GetEligible(ctx, rideID, c.driverID)
	if err != nil {
		return err
	}
	if offer == nil || msg.MatchingGeneration <= 0 || msg.MatchingGeneration != offer.Generation {
		return nil // stale or unauthorized acknowledgement
	}
	first, err := c.telemetry.RecordClientAck(ctx, rideID, c.driverID, offer.Generation)
	if err == nil && first {
		observability.OfferRouteEventsTotal.WithLabelValues("client_acked").Inc()
	}
	return err
}
