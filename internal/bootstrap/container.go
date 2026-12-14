package bootstrap

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/application"
	applicationdemand "github.com/ashadashraf/ride-hail-app/internal/application/demand"
	applicationdriver "github.com/ashadashraf/ride-hail-app/internal/application/driver"
	applicationlocality "github.com/ashadashraf/ride-hail-app/internal/application/locality"
	applicationlocation "github.com/ashadashraf/ride-hail-app/internal/application/location"
	"github.com/ashadashraf/ride-hail-app/internal/application/matching"
	applicationoccupancy "github.com/ashadashraf/ride-hail-app/internal/application/occupancy"
	applicationsurge "github.com/ashadashraf/ride-hail-app/internal/application/surge"
	"github.com/ashadashraf/ride-hail-app/internal/bootstrap/builders"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/kafka"
	applogger "github.com/ashadashraf/ride-hail-app/internal/infrastructure/logger"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/realtime"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"go.uber.org/zap"
)

type Container struct {
	DB          *sql.DB
	RedisClient *redis.Client
	EventRouter *application.EventRouter

	RideService                  *application.RideService
	MatchingEngine               *application.MatchingEngine
	DriverService                *applicationdriver.DriverService
	DriverResponseService        *applicationdriver.DriverResponseService
	DriverResponseCommandService *applicationdriver.DriverResponseCommandService
	DriverLocationService        *applicationlocation.DriverLocationService
	DriverDeviceService          *applicationdriver.DriverDeviceService
	DriverMetricsService         *applicationdriver.DriverMetricsService
	H3RecoveryService            *applicationlocation.H3RecoveryService
	GeoService                   *redis.GeoService
	DriverCache                  *redis.DriverCache

	OutboxRepo         ports.OutboxRepository
	ProcessedEventRepo *postgres.ProcessedEventRepository
	DriverLocker       ports.DriverLocker
	TxManager          *postgres.TxManager

	OfferExpirationWorker *matching.OfferExpirationWorker
	DriverOfferHandler    *matching.DriverOfferHandler

	RideProducer  *kafka.Producer
	MatchProducer *kafka.Producer
	DLQProducer   *kafka.Producer

	RealtimeHub                *realtime.Hub
	OfferRouteSubscriber       *realtime.OfferRouteSubscriber
	DriverSessionRegistry      *redis.DriverSessionRegistry
	OfferDeliveryReader        ports.OfferDeliveryReader
	OfferDeliveryTelemetry     ports.OfferDeliveryTelemetry
	InstanceID                 uuid.UUID
	HeartbeatRecoveryWorker    *realtime.HeartbeatRecoveryWorker
	H3ReconciliationWorker     *applicationlocation.H3ReconciliationWorker
	DemandReconciliationWorker *applicationdemand.DemandReconciliationWorker
	DemandStore                ports.CellDemandStore
	DemandService              *applicationdemand.DemandService
	DemandRecoveryService      *applicationdemand.DemandRecoveryService
	LocalityService            *applicationlocality.LocalityService
	LocalityRepository         *postgres.LocalityRepository
	SurgePolicyRepository      *postgres.SurgePolicyRepository
	SurgePolicyCache           *applicationsurge.SurgePolicyCache
	SurgePolicyRefreshWorker   *applicationsurge.SurgePolicyRefreshWorker
	SurgeService               *applicationsurge.SurgeService
	OccupancyStore             ports.CellOccupancyStore
	OccupancyService           *applicationoccupancy.OccupancyService
	Config                     *config.Config

	Logger *zap.Logger
}

func NewContainer() (*Container, error) {
	cfg := config.Load()
	if err := cfg.ValidateRuntime(); err != nil {
		return nil, err
	}

	// -- Logger --
	log, err := applogger.New()
	if err != nil {
		return nil, err
	}

	// --- Database ---
	dbCtx, cancelDB := context.WithTimeout(context.Background(), cfg.DatabaseConnectTimeout)
	defer cancelDB()
	db, err := postgres.NewDB(dbCtx, cfg.DatabaseURL, postgres.PoolOptions{
		MaxOpenConns:    cfg.DatabaseMaxOpenConns,
		MaxIdleConns:    cfg.DatabaseMaxIdleConns,
		ConnMaxLifetime: cfg.DatabaseConnMaxLifetime,
		ConnMaxIdleTime: cfg.DatabaseConnMaxIdleTime,
	})
	if err != nil {
		return nil, err
	}

	// -- Repos --
	rideRepo := postgres.NewRideRepository(db)
	geographyResolver := postgres.NewPostGISResolver(db)
	serviceAreaPolicy := postgres.NewServiceAreaPolicyRepository(geographyResolver)
	driverAuthorization := postgres.NewDriverAuthorizationRepository(db)
	driverRepo := postgres.NewDriverRepository(db)
	offerExpirationRepo := postgres.NewOfferExpirationRepository(db)
	offerDeliveryRepo := postgres.NewOfferDeliveryRepository(db)
	outboxRepo := postgres.NewOutboxRepository(db)
	processedEventRepo := postgres.NewProcessedEventRepository(db)
	driverPushTokenRepo := postgres.NewDriverPushTokenRepository(db)
	metricsRepo := postgres.NewDriverMetricsRepository(db)

	// -- Infra --
	txManager := postgres.NewTxManager(db)

	// -- Geo --
	h3Service := geo.NewH3Service(cfg.H3.Resolution, cfg.H3.SearchRing)
	localityRepo := postgres.NewLocalityRepository(db, h3Service)
	surgePolicyRepo := postgres.NewSurgePolicyRepository(db)

	// --- Redis ---
	redisClient, err := redis.NewClient(cfg.RedisAddr)
	if err != nil {
		_ = db.Close()
		return nil, err
	}

	geoService := redis.NewGeoService(redisClient, time.Duration(cfg.H3.DriverCellTTLSeconds)*time.Second)
	driverCache := redis.NewDriverCache(redisClient, redis.DriverCacheOptions{
		HeartbeatTTL: time.Duration(cfg.Realtime.HeartbeatTTLSeconds) * time.Second,
		SessionTTL:   time.Duration(cfg.Realtime.ConnectionTTLSeconds) * time.Second,
	})
	registry := redis.NewDriverSessionRegistry(redisClient, time.Duration(cfg.Realtime.ConnectionTTLSeconds)*time.Second)
	telemetry := redis.NewOfferDeliveryTelemetry(redisClient, time.Duration(cfg.Realtime.OfferDeliveryTTLSeconds)*time.Second)
	bus := realtime.NewOfferRouteBus(redisClient)
	instanceID := uuid.New()
	driverLocker := redis.NewRedisDriverLocker(
		redisClient,
		redis.DriverLockerOptions{
			LockTTL: time.Duration(cfg.Locking.DriverLockTTLSeconds) * time.Second,
		},
	)
	offerExpirationWorker := matching.NewOfferExpirationWorker(offerExpirationRepo, txManager, outboxRepo, driverLocker, cfg.OfferExpiration.PollInterval, cfg.OfferExpiration.BatchSize, log)
	h3Index := redis.NewH3DriverIndex(
		redisClient,
		redis.H3DriverIndexOptions{
			DriverCellTTL: time.Duration(cfg.H3.DriverCellTTLSeconds) * time.Second,
		},
	)
	densityProvider := redis.NewH3DensityProvider(redisClient, h3Service)
	demandStore := redis.NewRedisDemandStore(
		redisClient,
		redis.DemandStoreOptions{
			DemandTTL: time.Duration(cfg.Demand.DemandTTLSeconds) * time.Second,
		},
	)
	occupancyStore := redis.NewRedisOccupancyStore(
		redisClient,
		redis.OccupancyStoreOptions{
			WarmImbalanceThreshold: cfg.Occupancy.WarmImbalanceThreshold,
			HotImbalanceThreshold:  cfg.Occupancy.HotImbalanceThreshold,
			MinDemandForHot:        cfg.Occupancy.MinDemandForHot,
			DemandTTL:              time.Duration(cfg.Demand.DemandTTLSeconds) * time.Second,
		},
	)

	// -- Kafka Produers ---
	brokers := strings.Split(cfg.KafkaBrokers, ",")
	rideProducer := kafka.NewProducer(brokers, "ride.events")
	matchProducer := kafka.NewProducer(brokers, "match.events")
	dlqProducer := kafka.NewProducer(brokers, "ride.events.dlq")

	// -- Real-Time Services ---
	realtimeHub := realtime.NewHub()
	pushNotifier := realtime.NewUnavailablePushNotifier()

	driverOfferGateway := realtime.NewDriverOfferGateway(
		registry,
		bus,
		offerDeliveryRepo,
		telemetry,
		pushNotifier,
	)
	offerRouteSubscriber := realtime.NewOfferRouteSubscriber(instanceID, bus, registry, realtimeHub, offerDeliveryRepo, telemetry, pushNotifier)

	// --- Application Utilities (Ranking Engine) ---
	retryPolicy := matching.NewRetryPolicy(cfg.MatchingRetry)

	// --- Application Services ---
	rideService := application.NewRideService(rideRepo, txManager, outboxRepo, geographyResolver, serviceAreaPolicy, driverRepo)
	identityRepository := postgres.NewIdentityRepository(db)
	rideService.SetAuthorizer(identityRepository)

	// -----------------------------------------------------------------------------
	// Candidate Discovery
	// -----------------------------------------------------------------------------

	geoRefiner := builders.BuildGeoRefiner(geoService)

	candidateSearcher := builders.BuildCandidateSearcher(
		cfg,
		h3Service,
		h3Index,
		geoService,
		densityProvider,
		geoRefiner,
	)

	// -----------------------------------------------------------------------------
	// Candidate Ranking
	// -----------------------------------------------------------------------------

	ranker, err := builders.BuildRanker(cfg)
	if err != nil {
		_ = redisClient.GetRaw().Close()
		_ = db.Close()
		return nil, err
	}

	// -----------------------------------------------------------------------------
	// Candidate Pipeline
	// -----------------------------------------------------------------------------

	candidatePipeline := builders.BuildCandidatePipeline(
		driverCache,
		driverCache,
		ranker,
	)

	matchingEngine := application.NewMatchingEngine(driverRepo, driverLocker, outboxRepo, geographyResolver, serviceAreaPolicy, driverAuthorization, candidateSearcher, candidatePipeline, cfg, retryPolicy, log)

	driverLocationService := applicationlocation.NewDriverLocationService(driverCache, h3Service, cfg)
	driverService := applicationdriver.NewDriverService(driverRepo, txManager, outboxRepo, driverLocationService)
	driverService.SetAuthorizer(identityRepository)
	driverResponseService := applicationdriver.NewDriverResponseService(rideRepo, driverRepo, driverLocker, outboxRepo, geographyResolver, serviceAreaPolicy, driverAuthorization, log)
	driverResponseCommandService := applicationdriver.NewDriverResponseCommandService(txManager, outboxRepo)
	driverResponseCommandService.SetAuthorizer(identityRepository)
	driverDeviceService := applicationdriver.NewDriverDeviceService(txManager, driverPushTokenRepo, outboxRepo)
	driverMetricsService := applicationdriver.NewDriverMetricsService(txManager, metricsRepo, driverCache)
	h3RecoveryService := applicationlocation.NewH3RecoveryService(driverRepo, h3Service, driverCache, log)
	h3RecoveryService.SetBatchSize(cfg.H3.ReconciliationBatchSize)

	demandService := applicationdemand.NewDemandService(demandStore, h3Service, rideRepo, log)
	demandRecoveryService := applicationdemand.NewDemandRecoveryService(rideRepo, h3Service, demandStore, log)
	demandRecoveryService.SetBatchSize(cfg.Demand.ReconciliationBatchSize)

	occupancyService := applicationoccupancy.NewOccupancyService(occupancyStore, h3Service, log)
	localityService := applicationlocality.NewLocalityService(localityRepo, localityRepo)
	surgeMetrics := observability.SurgeMetrics{}
	surgePolicyCache := applicationsurge.NewSurgePolicyCache(
		surgePolicyRepo,
		time.Duration(cfg.SurgePolicy.MaxStalenessSeconds)*time.Second,
	)
	surgePolicyRefreshWorker := applicationsurge.NewSurgePolicyRefreshWorker(
		surgePolicyCache,
		time.Duration(cfg.SurgePolicy.RefreshIntervalSeconds)*time.Second,
		surgeMetrics,
		log,
	)
	surgeService := applicationsurge.NewSurgeService(h3Service, localityRepo, surgePolicyCache, occupancyService, surgeMetrics, log)

	// -- Handlers --
	driverOfferHandler := matching.NewDriverOfferHandler(driverCache, driverOfferGateway, cfg, log)

	heartbeatRecoveryWorker := realtime.NewHeartbeatRecoveryWorker(
		driverCache, driverService, time.Duration(cfg.Realtime.HeartbeatRecoveryIntervalSeconds)*time.Second, log,
	)
	h3ReconciliationWorker := applicationlocation.NewH3ReconciliationWorker(
		h3RecoveryService,
		cfg.H3.ReconciliationEnabled,
		time.Duration(cfg.H3.ReconciliationIntervalSeconds)*time.Second,
		log,
		time.Duration(cfg.H3.ReconciliationDeadlineSeconds)*time.Second,
	)
	demandReconciliationWorker := applicationdemand.NewDemandReconciliationWorker(
		demandRecoveryService,
		occupancyService,
		cfg.Demand.ReconciliationEnabled,
		time.Duration(cfg.Demand.ReconciliationIntervalSeconds)*time.Second,
		log,
		time.Duration(cfg.Demand.ReconciliationDeadlineSeconds)*time.Second,
	)

	eventRouter := application.NewEventRouter(
		txManager,
		processedEventRepo,
		rideService,
		matchingEngine,
		driverOfferHandler,
		driverResponseService,
		driverMetricsService,
		driverRepo,
		driverCache,
		demandService,
		driverLocker,
		log,
	)

	return &Container{
		DB:                           db,
		RedisClient:                  redisClient,
		EventRouter:                  eventRouter,
		RideService:                  rideService,
		MatchingEngine:               matchingEngine,
		DriverService:                driverService,
		DriverResponseService:        driverResponseService,
		DriverResponseCommandService: driverResponseCommandService,
		DriverLocationService:        driverLocationService,
		DriverDeviceService:          driverDeviceService,
		DriverMetricsService:         driverMetricsService,
		H3RecoveryService:            h3RecoveryService,
		GeoService:                   geoService,
		DriverCache:                  driverCache,
		OutboxRepo:                   outboxRepo,
		ProcessedEventRepo:           processedEventRepo,
		DriverLocker:                 driverLocker,
		TxManager:                    txManager,
		OfferExpirationWorker:        offerExpirationWorker,
		DriverOfferHandler:           driverOfferHandler,
		RideProducer:                 rideProducer,
		MatchProducer:                matchProducer,
		DLQProducer:                  dlqProducer,
		RealtimeHub:                  realtimeHub,
		OfferRouteSubscriber:         offerRouteSubscriber,
		DriverSessionRegistry:        registry,
		OfferDeliveryReader:          offerDeliveryRepo,
		OfferDeliveryTelemetry:       telemetry,
		InstanceID:                   instanceID,
		HeartbeatRecoveryWorker:      heartbeatRecoveryWorker,
		H3ReconciliationWorker:       h3ReconciliationWorker,
		DemandReconciliationWorker:   demandReconciliationWorker,
		DemandStore:                  demandStore,
		DemandService:                demandService,
		DemandRecoveryService:        demandRecoveryService,
		OccupancyStore:               occupancyStore,
		OccupancyService:             occupancyService,
		LocalityService:              localityService,
		LocalityRepository:           localityRepo,
		SurgePolicyRepository:        surgePolicyRepo,
		SurgePolicyCache:             surgePolicyCache,
		SurgePolicyRefreshWorker:     surgePolicyRefreshWorker,
		SurgeService:                 surgeService,
		Config:                       cfg,
		Logger:                       log,
	}, nil
}

func (c *Container) Close() error {
	return errors.Join(
		c.RideProducer.Close(), c.MatchProducer.Close(), c.DLQProducer.Close(),
		c.RedisClient.GetRaw().Close(), c.DB.Close(),
	)
}
