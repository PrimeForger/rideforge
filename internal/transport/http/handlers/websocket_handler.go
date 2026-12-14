package handlers

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	applicationlocation "github.com/ashadashraf/ride-hail-app/internal/application/location"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/realtime"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

type WebSocketHandler struct {
	SessionObserver       ports.SessionSecurityObserver
	Revalidate            func(context.Context, string) (ports.Principal, error)
	hub                   *realtime.Hub
	geo                   *redis.GeoService
	driverCache           *redis.DriverCache
	driverLocationService *applicationlocation.DriverLocationService
	registry              *redis.DriverSessionRegistry
	subscriber            *realtime.OfferRouteSubscriber
	offers                ports.OfferDeliveryReader
	telemetry             ports.OfferDeliveryTelemetry
	instanceID            uuid.UUID
	jwtSecret             string
	cfg                   *config.RealtimeConfig
}

func NewWebSocketHandler(
	hub *realtime.Hub,
	geo *redis.GeoService,
	driverCache *redis.DriverCache,
	driverLocationService *applicationlocation.DriverLocationService,
	registry *redis.DriverSessionRegistry,
	subscriber *realtime.OfferRouteSubscriber,
	offers ports.OfferDeliveryReader,
	telemetry ports.OfferDeliveryTelemetry,
	instanceID uuid.UUID,
	jwtSecret string,
	cfg *config.RealtimeConfig,
) *WebSocketHandler {
	return &WebSocketHandler{
		hub:                   hub,
		geo:                   geo,
		driverCache:           driverCache,
		driverLocationService: driverLocationService,
		registry:              registry,
		subscriber:            subscriber,
		offers:                offers,
		telemetry:             telemetry,
		instanceID:            instanceID,
		jwtSecret:             jwtSecret,
		cfg:                   cfg,
	}
}

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
}

func (h *WebSocketHandler) DriverSocket(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Origin") != "" {
		http.Error(w, "browser realtime is not enabled", 403)
		return
	}
	const prefix = "Bearer "
	authorization := r.Header.Get("Authorization")
	if !strings.HasPrefix(authorization, prefix) {
		http.Error(w, "driver authentication required", http.StatusUnauthorized)
		return
	}
	p, trusted := ports.PrincipalFromContext(r.Context())
	driverID := p.DriverID
	var err error
	if !trusted {
		driverID, err = verifyDriverToken(strings.TrimPrefix(authorization, prefix), h.jwtSecret)
	}
	if err != nil {
		http.Error(w, "invalid driver authentication", http.StatusUnauthorized)
		return
	}
	if h.subscriber == nil || !h.subscriber.Ready() {
		http.Error(w, "offer routing unavailable", http.StatusServiceUnavailable)
		return
	}

	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	client := realtime.NewClient(
		driverID,
		redis.DriverSession{InstanceID: h.instanceID, SessionID: uuid.New()},
		conn,
		h.hub,
		h.geo,
		h.driverCache,
		h.registry,
		h.offers,
		h.telemetry,
		h.driverLocationService,
		h.cfg,
	)
	if trusted {
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		go func() {
			endSession := func(reason string) {
				client.Close()
				if h.SessionObserver != nil {
					auditCtx, cancel := context.WithTimeout(context.Background(), time.Second)
					defer cancel()
					h.SessionObserver.SessionEnded(auditCtx, p.AccountID, reason)
				}
			}
			expiry := time.NewTimer(time.Until(p.ExpiresAt))
			defer expiry.Stop()
			check := time.NewTicker(5 * time.Second)
			defer check.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-expiry.C:
					endSession("expired")
					return
				case <-check.C:
					if h.Revalidate == nil {
						endSession("unavailable")
						return
					}
					current, err := h.Revalidate(ctx, strings.TrimPrefix(authorization, prefix))
					if err != nil || current.DriverID != driverID || (current.DriverApproval != "APPROVED" && !(current.DriverApproval == "SUSPENDED" && current.ActiveAssignment)) {
						reason := "revoked"
						if errors.Is(err, ports.ErrIdentityUnavailable) {
							reason = "unavailable"
						}
						endSession(reason)
						return
					}
				}
			}
		}()
	}

	_ = client.Start(r.Context())
}
