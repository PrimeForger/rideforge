# Configuration Management (`internal/config`)

## Purpose
Parses environment variables into typed configuration structs with strict default values, providing immutable runtime settings across the application.

## Public Interface

`IdentityConfig`, `LoadIdentity` and `IdentityConfig.Validate` define Firebase project/environment and App Check configuration.
`Config` includes `Role`, `ProbeAddr`, `ShutdownTimeout`, PostgreSQL pool settings, `KafkaConsumerGroup`, `RedisAddr`, `KafkaBrokers`, `HTTPAddr`, and `DriverWSJWTSecret`. `ValidateRuntime` rejects invalid role and essential settings before dependencies are opened.

`Config` struct, `Load() *Config`, and sub-configs: `H3Config`, `RankingConfig`, `RealtimeConfig`, `MatchingConfig`, `MatchingRetryConfig`, `LockingConfig`, `OfferExpirationConfig`, `KafkaConsumerConfig`, `DemandConfig`, `OccupancyConfig`, `SurgePolicyConfig`, `RoutingConfig`, `ExpansionProfileConfig`, and `ObservabilityConfig`. `Config.DatabaseURL` reads the required runtime `DATABASE_URL`.

`ProfilingConfig` and its Validate method govern opt-in private profiling.

## Dependencies
`fmt`, `os`, `strconv`, `strings`, and `time`. Standard library only; zero internal or external framework dependencies.

## Invariants & Gotchas

Security verification selected Go 1.26.12 and Firebase SDK v4.23.0 after linked vulnerability findings. `FIREBASE_PROJECT_NUMBER` is required for App Check numeric-audience verification. Production workers also reject emulator/legacy settings while requiring no Firebase client or credentials.


`IdentityConfig`, `LoadIdentity` and `Validate` require FIREBASE_PROJECT_ID for APIs and explicit ENVIRONMENT/App Check modes. Production rejects emulator and legacy/test signing configuration and requires App Check enforcement. An emulator is limited to local/test demo- projects. The earlier API DRIVER_WS_JWT_SECRET requirement is superseded; workers require no Firebase project or credentials. See docs/runbooks/firebase_authentication.md.


Per-ride persisted policy is authoritative: five total attempts, ten-second business retries and a 120-second overall deadline. MAX_DRIVER_ATTEMPTS does not override or reset that policy.
`H3_RECONCILIATION_BATCH_SIZE` and `DEMAND_RECONCILIATION_BATCH_SIZE` default to 100 and are capped at 1000. Their `*_RECONCILIATION_DEADLINE_SECONDS` settings default to 20. Both workers run once at startup and then at their configured interval (default 300 seconds). Each bounded page processes one PostgreSQL page and one Redis scan page; a worker continues PostgreSQL pages until a full pass or deadline. Redis cursors resume on later runs.
`LOCATION_SEQ_TTL_SECONDS` was removed. Accepted sequence metadata lives with the Redis driver hash for the active server-issued location session. `H3_DRIVER_CELL_TTL_SECONDS` bounds spatial discovery freshness; `DRIVER_HEARTBEAT_TTL_SECONDS` and `CONNECTION_TTL_SECONDS` bound heartbeat and location-session liveness.
`OCCUPANCY_MIN_DEMAND_FOR_HOT` defaults to 2 and controls Phase B cell classification. The separate PostgreSQL surge policy `minimum_demand` defaults to 3 and controls whether Phase C applies a multiplier, so a HOT cell can still receive the base multiplier.
Values are loaded once at startup and treated as immutable thereafter. Unset or invalid environment variables fall back to production-safe defaults specified in the environment parsing helpers. Surge policy snapshots refresh using `SURGE_POLICY_REFRESH_INTERVAL_SECONDS`; consumers stop using a snapshot older than `SURGE_POLICY_MAX_STALENESS_SECONDS` and safely use the base multiplier. Both settings are normalized so the staleness limit exceeds the refresh interval.
`DATABASE_URL` has no credential default. `DRIVER_WS_JWT_SECRET` is a historical fixture setting, is unused by the real API, and is rejected in production. APIs require the Firebase configuration described above. `RIDEFORGE_ROLE` defaults to `api`; `PROBE_ADDR` defaults to `:8082`; `SHUTDOWN_TIMEOUT` defaults to 15s. `DATABASE_MAX_OPEN_CONNS` defaults to 10, `DATABASE_MAX_IDLE_CONNS` to 5, connection maximum lifetime to 30m, and idle lifetime to 5m. `REDIS_ADDR` defaults to `localhost:6379`, `KAFKA_BROKERS` to `localhost:9092`, `KAFKA_CONSUMER_GROUP` to `matching-group`, and `HTTP_ADDR` to `:8080`. `DATABASE_CONNECT_TIMEOUT` bounds the startup ping. The migration job uses a separate connection to the same logical database.
`KAFKA_CONSUMER_MAX_ATTEMPTS` defaults to 3, `KAFKA_CONSUMER_INITIAL_BACKOFF` to 100ms, and `KAFKA_CONSUMER_MAX_BACKOFF` to 2s. The Kafka adapter normalizes nonpositive attempt/backoff values and ensures the maximum backoff is at least the initial backoff.
`OFFER_EXPIRATION_POLL_INTERVAL` defaults to 1s and is clamped to 100ms–1m. `OFFER_EXPIRATION_BATCH_SIZE` defaults to 50 and is capped at 500. The worker normalizes nonpositive values to the defaults. These settings bound one PostgreSQL deadline scan and its idle polling frequency.

`OUTBOX_POLL_INTERVAL` defaults to `100ms`; runtime validation accepts `50ms`–`2s` and rejects malformed durations. It configures the worker's cancellation-aware idle delay after each bounded pass. Recoverable pass errors wait two seconds independently of this setting. No listener connection is added.

`DISCOVERY_MAX_RAW_CANDIDATES` defaults to 200, runtime-valid range 1–2000. `DISCOVERY_TIMEOUT` defaults to 2s, valid 100ms–10s; malformed duration is rejected. Transfer allowance derives as 4× raw and GEO rounds are capped at four. These are discovery work settings, not the persisted five-attempt/ten-second/120-second ride policy. H3 resolution, producer and outbox settings are unchanged.

Stage 8.5B.3 readiness contract:

ProfilingConfig: PROFILING_ENABLED=false, PROFILING_ADDR=127.0.0.1:6060, PROFILING_MAX_SECONDS=15 (1?30), PROFILING_MUTEX_FRACTION=0 (0?1000000), PROFILING_BLOCK_RATE=0 (0?1000000000ns). Enabled configuration must use a literal loopback address and valid port. These options do not change production pool, publication, partition or discovery defaults.

## Human-Approval Required
No (unless changing critical matching/locking default timeouts, which require alignment with dispatch rules).

## Related ADRs
ADR-0024 (Configuration and Environment Strategy).

## Known Issues / Tech Debt
Environment variables are read directly from `os.Getenv`; external secret manager integration (HashiCorp Vault / AWS Secrets Manager) is planned for production deployment.
