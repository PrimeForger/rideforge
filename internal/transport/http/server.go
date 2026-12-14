package httptransport

import (
	"context"
	"github.com/ashadashraf/ride-hail-app/internal/application"
	applicationdriver "github.com/ashadashraf/ride-hail-app/internal/application/driver"
	applicationlocation "github.com/ashadashraf/ride-hail-app/internal/application/location"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/realtime"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/ashadashraf/ride-hail-app/internal/transport/http/handlers"
	"github.com/google/uuid"
)

type Server struct {
	lifecycleHandler *handlers.RideLifecycleHandler
	rideHandler      *handlers.RideHandler
	driverHandler    *handlers.DriverHandler
	webSocketHandler *handlers.WebSocketHandler
}

// SetSessionRevalidator installs bounded credential/account checks for long-lived sockets.
func (s *Server) SetSessionRevalidator(check func(context.Context, string) (ports.Principal, error)) {
	s.webSocketHandler.Revalidate = check
}

func (s *Server) SetSessionSecurityObserver(observer ports.SessionSecurityObserver) {
	s.webSocketHandler.SessionObserver = observer
}

func NewServer(
	rideService *application.RideService,
	driverService *applicationdriver.DriverService,
	driverResponseCommandService *applicationdriver.DriverResponseCommandService,
	driverLocationService *applicationlocation.DriverLocationService,
	driverDeviceService *applicationdriver.DriverDeviceService,
	realtimeHub *realtime.Hub,
	geoService *redis.GeoService,
	driverCache *redis.DriverCache,
	registry *redis.DriverSessionRegistry,
	subscriber *realtime.OfferRouteSubscriber,
	offers ports.OfferDeliveryReader,
	telemetry ports.OfferDeliveryTelemetry,
	instanceID uuid.UUID,
	jwtSecret string,
	realtimeCfg *config.RealtimeConfig,
) *Server {

	return &Server{
		lifecycleHandler: handlers.NewRideLifecycleHandler(rideService, jwtSecret),
		rideHandler:      handlers.NewRideHandler(rideService),
		driverHandler: handlers.NewDriverHandler(
			driverService,
			driverResponseCommandService,
			driverDeviceService,
			registry,
			instanceID,
			jwtSecret,
		),
		webSocketHandler: handlers.NewWebSocketHandler(
			realtimeHub,
			geoService,
			driverCache,
			driverLocationService,
			registry,
			subscriber,
			offers,
			telemetry,
			instanceID,
			jwtSecret,
			realtimeCfg,
		),
	}
}
