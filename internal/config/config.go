package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

const defaultDatabaseConnectTimeout = 5 * time.Second

type RankingConfig struct {
	DistanceWeight     float64
	AcceptanceWeight   float64
	CancellationWeight float64
	TimeoutWeight      float64
	RatingWeight       float64
	ExperienceWeight   float64
	FairnessWeight     float64
	MaxETASeconds      float64
}

type RealtimeConfig struct {
	MaxLocationAccuracyMeters        float64
	MinLocationIntervalMs            int
	HeartbeatTTLSeconds              int
	ConnectionTTLSeconds             int
	OfferDeliveryTTLSeconds          int
	HeartbeatRecoveryIntervalSeconds int
}

type MatchingConfig struct {
	DiscoveryMaxRaw       int
	DiscoveryTimeout      time.Duration
	SparseDriverThreshold int
	DenseDriverThreshold  int
}

type MatchingRetryConfig struct {
	BaseRadiusKm       float64
	MaxRadiusKm        float64
	BaseOfferBatchSize int
	MaxOfferBatchSize  int
	BaseCandidateLimit int
	MaxCandidateLimit  int
	BaseOfferTimeoutMs int
	MinOfferTimeoutMs  int
	MaxOfferTimeoutMs  int
}

type LockingConfig struct {
	DriverLockTTLSeconds int
}

type OfferExpirationConfig struct {
	PollInterval time.Duration
	BatchSize    int
}

type KafkaConsumerConfig struct {
	MaxAttempts    int
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
}

type ObservabilityConfig struct {
	ServiceName    string
	Environment    string
	OTLPEndpoint   string
	TracingEnabled bool
	MetricsEnabled bool
}

type H3Config struct {
	Enabled                       bool
	Resolution                    int
	SearchRing                    int
	DriverCellTTLSeconds          int
	ReconciliationEnabled         bool
	ReconciliationIntervalSeconds int
	ReconciliationBatchSize       int
	ReconciliationDeadlineSeconds int
}

type RoutingConfig struct {
	Provider string
}

type DemandConfig struct {
	DemandTTLSeconds              int
	ReconciliationEnabled         bool
	ReconciliationIntervalSeconds int
	ReconciliationBatchSize       int
	ReconciliationDeadlineSeconds int
}

type OccupancyConfig struct {
	WarmImbalanceThreshold float64
	HotImbalanceThreshold  float64
	MinDemandForHot        int // HOT classification threshold; surge policy minimum_demand is configured separately.
}

type SurgePolicyConfig struct {
	RefreshIntervalSeconds int
	MaxStalenessSeconds    int
}

type ExpansionProfileConfig struct {
	SparseRingStep      int
	SparseMaxCells      int
	SparseMaxCandidates int

	NormalRingStep      int
	NormalMaxCells      int
	NormalMaxCandidates int

	DenseRingStep      int
	DenseMaxRing       int
	DenseMaxCells      int
	DenseMaxCandidates int

	DefaultRingStep      int
	DefaultMaxCells      int
	DefaultMaxCandidates int
}

type Config struct {
	Profiling               ProfilingConfig
	Role                    string
	ProbeAddr               string
	ShutdownTimeout         time.Duration
	DatabaseURL             string
	DatabaseConnectTimeout  time.Duration
	DatabaseMaxOpenConns    int
	DatabaseMaxIdleConns    int
	DatabaseConnMaxLifetime time.Duration
	DatabaseConnMaxIdleTime time.Duration
	RedisAddr               string
	KafkaBrokers            string
	KafkaConsumerGroup      string
	OutboxPollInterval      time.Duration
	HTTPAddr                string
	DriverWSJWTSecret       string
	OfferBatchSize          int
	MaxDriverAttempts       int
	SearchRadiusKm          float64
	DriverOfferTimeout      time.Duration

	Ranking         RankingConfig
	Realtime        RealtimeConfig
	Matching        MatchingConfig
	MatchingRetry   MatchingRetryConfig
	Locking         LockingConfig
	OfferExpiration OfferExpirationConfig
	KafkaConsumer   KafkaConsumerConfig
	Observability   ObservabilityConfig
	H3              H3Config
	Demand          DemandConfig
	Occupancy       OccupancyConfig
	SurgePolicy     SurgePolicyConfig
	Routing         RoutingConfig
	Expansion       ExpansionProfileConfig
}

func Load() *Config {
	cfg := &Config{
		Profiling:               loadProfiling(),
		Role:                    getString("RIDEFORGE_ROLE", "api"),
		ProbeAddr:               getString("PROBE_ADDR", ":8082"),
		ShutdownTimeout:         getDuration("SHUTDOWN_TIMEOUT", 15*time.Second),
		DatabaseURL:             os.Getenv("DATABASE_URL"),
		DatabaseConnectTimeout:  getDuration("DATABASE_CONNECT_TIMEOUT", defaultDatabaseConnectTimeout),
		DatabaseMaxOpenConns:    getInt("DATABASE_MAX_OPEN_CONNS", 10),
		DatabaseMaxIdleConns:    getInt("DATABASE_MAX_IDLE_CONNS", 5),
		DatabaseConnMaxLifetime: getDuration("DATABASE_CONN_MAX_LIFETIME", 30*time.Minute),
		DatabaseConnMaxIdleTime: getDuration("DATABASE_CONN_MAX_IDLE_TIME", 5*time.Minute),
		RedisAddr:               getString("REDIS_ADDR", "localhost:6379"),
		KafkaBrokers:            getString("KAFKA_BROKERS", "localhost:9092"),
		KafkaConsumerGroup:      getString("KAFKA_CONSUMER_GROUP", "matching-group"),
		OutboxPollInterval:      getDuration("OUTBOX_POLL_INTERVAL", 100*time.Millisecond),
		HTTPAddr:                getString("HTTP_ADDR", ":8080"),
		DriverWSJWTSecret:       os.Getenv("DRIVER_WS_JWT_SECRET"),
		OfferBatchSize:          getInt("OFFER_BATCH_SIZE", 3),
		MaxDriverAttempts:       getInt("MAX_DRIVER_ATTEMPTS", 5),
		SearchRadiusKm:          getFloat("SEARCH_RADIUS_KM", 5.0),
		DriverOfferTimeout:      getDuration("DRIVER_OFFER_TIMEOUT", 10*time.Second),
		OfferExpiration:         OfferExpirationConfig{PollInterval: getDuration("OFFER_EXPIRATION_POLL_INTERVAL", time.Second), BatchSize: getInt("OFFER_EXPIRATION_BATCH_SIZE", 50)},
		Ranking: RankingConfig{
			DistanceWeight:     getFloat("DISTANCE_WEIGHT", 0.35),
			AcceptanceWeight:   getFloat("ACCEPTANCE_WEIGHT", 0.20),
			CancellationWeight: getFloat("CANCELLATION_WEIGHT", 0.15),
			TimeoutWeight:      getFloat("TIMEOUT_WEIGHT", 0.10),
			RatingWeight:       getFloat("RATING_WEIGHT", 0.15),
			ExperienceWeight:   getFloat("EXPERIENCE_WEIGHT", 0.10),
			FairnessWeight:     getFloat("FAIRNESS_WEIGHT", 0.05),
			MaxETASeconds:      getFloat("MAX_ETA_SECONDS", 1200.0),
		},
		Realtime: RealtimeConfig{
			MaxLocationAccuracyMeters:        getFloat("MAX_LOCATION_ACCURACY_METERS", 100),
			MinLocationIntervalMs:            getInt("MIN_LOCATION_INTERVAL_MS", 1000),
			HeartbeatTTLSeconds:              getInt("DRIVER_HEARTBEAT_TTL_SECONDS", 30),
			ConnectionTTLSeconds:             getInt("DRIVER_CONNECTION_TTL_SECONDS", 60),
			OfferDeliveryTTLSeconds:          getInt("OFFER_DELIVERY_TTL_SECONDS", 1800),
			HeartbeatRecoveryIntervalSeconds: getInt("HEARTBEAT_RECOVERY_INTERVAL_SECONDS", 10),
		},
		Matching: MatchingConfig{
			DiscoveryMaxRaw:       getInt("DISCOVERY_MAX_RAW_CANDIDATES", 200),
			DiscoveryTimeout:      getDuration("DISCOVERY_TIMEOUT", 2*time.Second),
			SparseDriverThreshold: getInt("MATCHING_SPARSE_DRIVER_THRESHOLD", 5),
			DenseDriverThreshold:  getInt("MATCHING_DENSE_DRIVER_THRESHOLD", 25),
		},
		MatchingRetry: MatchingRetryConfig{
			BaseRadiusKm:       getFloat("MATCHING_BASE_RADIUS_KM", 5.0),
			MaxRadiusKm:        getFloat("MATCHING_MAX_RADIUS_KM", 25.0),
			BaseOfferBatchSize: getInt("MATCHING_BASE_OFFER_BATCH_SIZE", 3),
			MaxOfferBatchSize:  getInt("MATCHING_MAX_OFFER_BATCH_SIZE", 6),
			BaseCandidateLimit: getInt("MATCHING_BASE_CANDIDATE_LIMIT", 50),
			MaxCandidateLimit:  getInt("MATCHING_MAX_CANDIDATE_LIMIT", 150),
			BaseOfferTimeoutMs: getInt("DRIVER_OFFER_TIMEOUT_MS", 10000),
			MinOfferTimeoutMs:  getInt("DRIVER_OFFER_MIN_TIMEOUT_MS", 7000),
			MaxOfferTimeoutMs:  getInt("DRIVER_OFFER_MAX_TIMEOUT_MS", 15000),
		},
		Locking: LockingConfig{
			DriverLockTTLSeconds: getInt("DRIVER_LOCK_TTL_SECONDS", 20),
		},
		KafkaConsumer: KafkaConsumerConfig{
			MaxAttempts:    getInt("KAFKA_CONSUMER_MAX_ATTEMPTS", 3),
			InitialBackoff: getDuration("KAFKA_CONSUMER_INITIAL_BACKOFF", 100*time.Millisecond),
			MaxBackoff:     getDuration("KAFKA_CONSUMER_MAX_BACKOFF", 2*time.Second),
		},
		Observability: ObservabilityConfig{
			ServiceName:    getString("SERVICE_NAME", "rideforge-"+getString("RIDEFORGE_ROLE", "api")),
			Environment:    getString("ENVIRONMENT", "local"),
			OTLPEndpoint:   getString("OTEL_EXPORTER_OTLP_ENDPOINT", "localhost:4317"),
			TracingEnabled: getBool("TRACING_ENABLED", true),
			MetricsEnabled: getBool("METRICS_ENABLED", true),
		},
		H3: H3Config{
			Enabled:                       getBool("H3_ENABLED", true),
			Resolution:                    getInt("H3_RESOLUTION", 8),
			SearchRing:                    getInt("H3_SEARCH_RING", 1),
			DriverCellTTLSeconds:          getInt("H3_DRIVER_CELL_TTL_SECONDS", 90),
			ReconciliationEnabled:         getBool("H3_RECONCILIATION_ENABLED", true),
			ReconciliationIntervalSeconds: getInt("H3_RECONCILIATION_INTERVAL_SECONDS", 300),
			ReconciliationBatchSize:       getInt("H3_RECONCILIATION_BATCH_SIZE", 100),
			ReconciliationDeadlineSeconds: getInt("H3_RECONCILIATION_DEADLINE_SECONDS", 20),
		},
		Demand: DemandConfig{
			DemandTTLSeconds:              getInt("DEMAND_TTL_SECONDS", 1800),
			ReconciliationEnabled:         getBool("DEMAND_RECONCILIATION_ENABLED", true),
			ReconciliationIntervalSeconds: getInt("DEMAND_RECONCILIATION_INTERVAL_SECONDS", 300),
			ReconciliationBatchSize:       getInt("DEMAND_RECONCILIATION_BATCH_SIZE", 100),
			ReconciliationDeadlineSeconds: getInt("DEMAND_RECONCILIATION_DEADLINE_SECONDS", 20),
		},
		Occupancy: OccupancyConfig{
			WarmImbalanceThreshold: getFloat("OCCUPANCY_WARM_IMBALANCE_THRESHOLD", 1.2),
			HotImbalanceThreshold:  getFloat("OCCUPANCY_HOT_IMBALANCE_THRESHOLD", 1.5),
			MinDemandForHot:        getInt("OCCUPANCY_MIN_DEMAND_FOR_HOT", 2),
		},
		SurgePolicy: SurgePolicyConfig{
			RefreshIntervalSeconds: getInt("SURGE_POLICY_REFRESH_INTERVAL_SECONDS", 30),
			MaxStalenessSeconds:    getInt("SURGE_POLICY_MAX_STALENESS_SECONDS", 90),
		},
		Routing: RoutingConfig{
			Provider: getString("ROUTING_PROVIDER", "none"),
		},
		Expansion: ExpansionProfileConfig{
			SparseRingStep:       getInt("EXPANSION_SPARSE_RING_STEP", 2),
			SparseMaxCells:       getInt("EXPANSION_SPARSE_MAX_CELLS", 150),
			SparseMaxCandidates:  getInt("EXPANSION_SPARSE_MAX_CANDIDATES", 150),
			NormalRingStep:       getInt("EXPANSION_NORMAL_RING_STEP", 1),
			NormalMaxCells:       getInt("EXPANSION_NORMAL_MAX_CELLS", 80),
			NormalMaxCandidates:  getInt("EXPANSION_NORMAL_MAX_CANDIDATES", 80),
			DenseRingStep:        getInt("EXPANSION_DENSE_RING_STEP", 1),
			DenseMaxRing:         getInt("EXPANSION_DENSE_MAX_RING", 1),
			DenseMaxCells:        getInt("EXPANSION_DENSE_MAX_CELLS", 30),
			DenseMaxCandidates:   getInt("EXPANSION_DENSE_MAX_CANDIDATES", 30),
			DefaultRingStep:      getInt("EXPANSION_DEFAULT_RING_STEP", 1),
			DefaultMaxCells:      getInt("EXPANSION_DEFAULT_MAX_CELLS", 60),
			DefaultMaxCandidates: getInt("EXPANSION_DEFAULT_MAX_CANDIDATES", 60),
		},
	}

	cfg.normalizeWeights()
	if cfg.DatabaseConnectTimeout <= 0 {
		cfg.DatabaseConnectTimeout = defaultDatabaseConnectTimeout
	}
	cfg.validateMatching()
	cfg.validateH3()
	cfg.validateDemand()
	cfg.validateSurgePolicy()
	cfg.validateRealtime()
	return cfg
}

// ValidateRuntime rejects settings that would start a partial or unbounded role.
func (cfg *Config) ValidateRuntime() error {
	if err := cfg.Profiling.Validate(); err != nil {
		return err
	}
	if cfg.Matching.DiscoveryMaxRaw < 1 || cfg.Matching.DiscoveryMaxRaw > 2000 {
		return fmt.Errorf("DISCOVERY_MAX_RAW_CANDIDATES must be 1..2000")
	}
	if cfg.Matching.DiscoveryTimeout < 100*time.Millisecond || cfg.Matching.DiscoveryTimeout > 10*time.Second {
		return fmt.Errorf("DISCOVERY_TIMEOUT must be 100ms..10s")
	}
	if raw := os.Getenv("DISCOVERY_TIMEOUT"); raw != "" {
		if _, err := time.ParseDuration(raw); err != nil {
			return fmt.Errorf("DISCOVERY_TIMEOUT: %w", err)
		}
	}
	if raw := os.Getenv("OUTBOX_POLL_INTERVAL"); raw != "" {
		if _, err := time.ParseDuration(raw); err != nil {
			return fmt.Errorf("OUTBOX_POLL_INTERVAL must be a duration: %w", err)
		}
	}
	if cfg.OutboxPollInterval < 50*time.Millisecond || cfg.OutboxPollInterval > 2*time.Second {
		return fmt.Errorf("OUTBOX_POLL_INTERVAL must be 50ms..2s")
	}

	if cfg.Role != "api" && cfg.Role != "worker" {
		return fmt.Errorf("RIDEFORGE_ROLE must be api or worker")
	}
	if strings.TrimSpace(cfg.DatabaseURL) == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}
	if strings.TrimSpace(cfg.RedisAddr) == "" || strings.TrimSpace(cfg.KafkaBrokers) == "" {
		return fmt.Errorf("REDIS_ADDR and KAFKA_BROKERS are required")
	}
	if cfg.Role == "api" {
		if err := LoadIdentity().Validate(); err != nil {
			return err
		}
	}
	if cfg.Role == "worker" && os.Getenv("ENVIRONMENT") == "production" && (os.Getenv("FIREBASE_AUTH_EMULATOR_HOST") != "" || os.Getenv("FIREBASE_AUTH_MODE") != "" || os.Getenv("DRIVER_WS_JWT_SECRET") != "") {
		return fmt.Errorf("production workers reject emulator and legacy/test authentication configuration")
	}
	if cfg.DatabaseMaxOpenConns < 1 || cfg.DatabaseMaxOpenConns > 100 || cfg.DatabaseMaxIdleConns < 0 || cfg.DatabaseMaxIdleConns > cfg.DatabaseMaxOpenConns {
		return fmt.Errorf("DATABASE_MAX_OPEN_CONNS must be 1..100 and DATABASE_MAX_IDLE_CONNS must be 0..max open")
	}
	if cfg.DatabaseConnectTimeout <= 0 || cfg.DatabaseConnMaxLifetime <= 0 || cfg.DatabaseConnMaxIdleTime <= 0 || cfg.ShutdownTimeout <= 0 {
		return fmt.Errorf("database and shutdown durations must be positive")
	}
	if strings.TrimSpace(cfg.ProbeAddr) == "" || strings.TrimSpace(cfg.KafkaConsumerGroup) == "" {
		return fmt.Errorf("PROBE_ADDR and KAFKA_CONSUMER_GROUP are required")
	}
	for _, key := range []string{"DATABASE_MAX_OPEN_CONNS", "DATABASE_MAX_IDLE_CONNS"} {
		if raw := os.Getenv(key); raw != "" {
			if _, err := strconv.Atoi(raw); err != nil {
				return fmt.Errorf("%s must be an integer: %w", key, err)
			}
		}
	}
	for _, key := range []string{"DATABASE_CONN_MAX_LIFETIME", "DATABASE_CONN_MAX_IDLE_TIME", "SHUTDOWN_TIMEOUT"} {
		if raw := os.Getenv(key); raw != "" {
			if _, err := time.ParseDuration(raw); err != nil {
				return fmt.Errorf("%s must be a duration: %w", key, err)
			}
		}
	}
	return nil
}

func (cfg *Config) validateRealtime() {
	// The socket ping period is 20 seconds; leave room for delayed pongs.
	if cfg.Realtime.ConnectionTTLSeconds < 45 {
		cfg.Realtime.ConnectionTTLSeconds = 60
	}
	if cfg.Realtime.OfferDeliveryTTLSeconds <= 0 {
		cfg.Realtime.OfferDeliveryTTLSeconds = 1800
	}
}

func (cfg *Config) validateSurgePolicy() {
	if cfg.SurgePolicy.RefreshIntervalSeconds <= 0 {
		cfg.SurgePolicy.RefreshIntervalSeconds = 30
	}
	if cfg.SurgePolicy.MaxStalenessSeconds <= cfg.SurgePolicy.RefreshIntervalSeconds {
		cfg.SurgePolicy.MaxStalenessSeconds = cfg.SurgePolicy.RefreshIntervalSeconds * 3
	}
}

func (c *Config) normalizeWeights() {
	total :=
		c.Ranking.DistanceWeight +
			c.Ranking.AcceptanceWeight +
			c.Ranking.CancellationWeight +
			c.Ranking.TimeoutWeight +
			c.Ranking.RatingWeight +
			c.Ranking.ExperienceWeight +
			c.Ranking.FairnessWeight

	if total == 0 {
		return
	}

	c.Ranking.DistanceWeight /= total
	c.Ranking.AcceptanceWeight /= total
	c.Ranking.CancellationWeight /= total
	c.Ranking.TimeoutWeight /= total
	c.Ranking.RatingWeight /= total
	c.Ranking.ExperienceWeight /= total
	c.Ranking.FairnessWeight /= total
}

func (cfg *Config) validateMatching() {
	if cfg.Matching.SparseDriverThreshold >= cfg.Matching.DenseDriverThreshold {
		panic("MATCHING_SPARSE_DRIVER_THRESHOLD must be less than MATCHING_DENSE_DRIVER_THRESHOLD")
	}
}

func (cfg *Config) validateH3() {
	if cfg.H3.ReconciliationIntervalSeconds <= 0 {
		cfg.H3.ReconciliationIntervalSeconds = 300
	}
	if cfg.H3.ReconciliationBatchSize <= 0 || cfg.H3.ReconciliationBatchSize > 1000 {
		cfg.H3.ReconciliationBatchSize = 100
	}
	if cfg.H3.ReconciliationDeadlineSeconds <= 0 {
		cfg.H3.ReconciliationDeadlineSeconds = 20
	}
}

func (cfg *Config) validateDemand() {
	if cfg.Demand.ReconciliationIntervalSeconds <= 0 {
		cfg.Demand.ReconciliationIntervalSeconds = 300
	}
	if cfg.Demand.ReconciliationBatchSize <= 0 || cfg.Demand.ReconciliationBatchSize > 1000 {
		cfg.Demand.ReconciliationBatchSize = 100
	}
	if cfg.Demand.ReconciliationDeadlineSeconds <= 0 {
		cfg.Demand.ReconciliationDeadlineSeconds = 20
	}
}

func getInt(key string, def int) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	i, err := strconv.Atoi(v)
	if err != nil {
		return def
	}
	return i
}

func getFloat(key string, def float64) float64 {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return def
	}
	return f
}

func getString(key string, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func getBool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}

	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}

	return b
}

func getDuration(key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return def
	}
	return d
}
