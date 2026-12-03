# Configuration Management (`internal/config`)

## Purpose
Parses environment variables into typed configuration structs with strict default values, providing immutable runtime settings across the application.

## Public Interface
`Config` includes `Role`, `ProbeAddr`, `ShutdownTimeout`, PostgreSQL pool settings, `KafkaConsumerGroup`, `RedisAddr`, `KafkaBrokers`, `HTTPAddr`, and `DriverWSJWTSecret`. `ValidateRuntime` rejects invalid role and essential settings before dependencies are opened.

`Config` struct, `Load() *Config`, and sub-configs: `H3Config`, `RankingConfig`, `RealtimeConfig`, `MatchingConfig`, `MatchingRetryConfig`, `LockingConfig`, `OfferExpirationConfig`, `KafkaConsumerConfig`, `DemandConfig`, `OccupancyConfig`, `SurgePolicyConfig`, `RoutingConfig`, `ExpansionProfileConfig`, and `ObservabilityConfig`. `Config.DatabaseURL` reads the required runtime `DATABASE_URL`.

## Dependencies
`fmt`, `os`, `strconv`, `strings`, and `time`. Standard library only; zero internal or external framework dependencies.

## Invariants & Gotchas
`H3_RECONCILIATION_BATCH_SIZE` and `DEMAND_RECONCILIATION_BATCH_SIZE` default to 100 and are capped at 1000. Their `*_RECONCILIATION_DEADLINE_SECONDS` settings default to 20. Both workers run once at startup and then at their configured interval (default 300 seconds). Each bounded page processes one PostgreSQL page and one Redis scan page; a worker continues PostgreSQL pages until a full pass or deadline. Redis cursors resume on later runs.
`LOCATION_SEQ_TTL_SECONDS` was removed. Accepted sequence metadata lives with the Redis driver hash for the active server-issued location session. `H3_DRIVER_CELL_TTL_SECONDS` bounds spatial discovery freshness; `DRIVER_HEARTBEAT_TTL_SECONDS` and `CONNECTION_TTL_SECONDS` bound heartbeat and location-session liveness.
`OCCUPANCY_MIN_DEMAND_FOR_HOT` defaults to 2 and controls Phase B cell classification. The separate PostgreSQL surge policy `minimum_demand` defaults to 3 and controls whether Phase C applies a multiplier, so a HOT cell can still receive the base multiplier.
Values are loaded once at startup and treated as immutable thereafter. Unset or invalid environment variables fall back to production-safe defaults specified in the environment parsing helpers. Surge policy snapshots refresh using `SURGE_POLICY_REFRESH_INTERVAL_SECONDS`; consumers stop using a snapshot older than `SURGE_POLICY_MAX_STALENESS_SECONDS` and safely use the base multiplier. Both settings are normalized so the staleness limit exceeds the refresh interval.
`DATABASE_URL` has no credential default. `DRIVER_WS_JWT_SECRET` is required only for the API role and must be at least 32 bytes, shared with the trusted driver token issuer. `RIDEFORGE_ROLE` defaults to `api`; `PROBE_ADDR` defaults to `:8082`; `SHUTDOWN_TIMEOUT` defaults to 15s. `DATABASE_MAX_OPEN_CONNS` defaults to 10, `DATABASE_MAX_IDLE_CONNS` to 5, connection maximum lifetime to 30m, and idle lifetime to 5m. `REDIS_ADDR` defaults to `localhost:6379`, `KAFKA_BROKERS` to `localhost:9092`, `KAFKA_CONSUMER_GROUP` to `matching-group`, and `HTTP_ADDR` to `:8080`. `DATABASE_CONNECT_TIMEOUT` bounds the startup ping. The migration job uses a separate connection to the same logical database.
`KAFKA_CONSUMER_MAX_ATTEMPTS` defaults to 3, `KAFKA_CONSUMER_INITIAL_BACKOFF` to 100ms, and `KAFKA_CONSUMER_MAX_BACKOFF` to 2s. The Kafka adapter normalizes nonpositive attempt/backoff values and ensures the maximum backoff is at least the initial backoff.
`OFFER_EXPIRATION_POLL_INTERVAL` defaults to 1s and is clamped to 100ms–1m. `OFFER_EXPIRATION_BATCH_SIZE` defaults to 50 and is capped at 500. The worker normalizes nonpositive values to the defaults. These settings bound one PostgreSQL deadline scan and its idle polling frequency.

## Human-Approval Required
No (unless changing critical matching/locking default timeouts, which require alignment with dispatch rules).

## Related ADRs
ADR-0024 (Configuration and Environment Strategy).

## Known Issues / Tech Debt
Environment variables are read directly from `os.Getenv`; external secret manager integration (HashiCorp Vault / AWS Secrets Manager) is planned for production deployment.
