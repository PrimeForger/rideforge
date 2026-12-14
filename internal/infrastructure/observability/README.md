# Telemetry & Metrics Infrastructure (`internal/infrastructure/observability`)

## Purpose
Initializes OpenTelemetry distributed tracing and registers Prometheus metrics for HTTP, dispatch, Kafka, Redis, and surge decisions.

## Public Interface

`IdentityTelemetry.ObserveIdentity`, `RecordAuthorizationDenial` and `IdentitySessionEvents` expose fixed-label authentication/security metrics.
`DriverLocationUpdatesTotal` and `DriverLocationUpdateDurationSeconds` expose fixed transport and outcome labels for GPS validation, ordering, eligibility, Redis failure, and latency.
`RealtimeWebSocketConnections`, `OfferRouteSubscriberHealthy`, and `OfferRouteEventsTotal` expose Stage 8.3A routing health and outcomes.

`InitTracing(...) func(ctx) error`, `Register()`, `RegisterWithRegistry(...)`, and Prometheus metrics including `OfferExpirationBacklog`, `OfferExpirationResultsTotal`, `OfferExpirationDelaySeconds`, `OutboxPending`, `OutboxOldestAgeSeconds`, `OutboxResultsTotal`, `OutboxRetryAttemptsTotal`, `OutboxPublicationDurationSeconds`, `KafkaEventsProcessedTotal`, `KafkaRetriesTotal`, `KafkaRetryExhaustionsTotal`, `KafkaDLQPublicationsTotal`, `KafkaOffsetCommitFailuresTotal`, `KafkaEventProcessingDurationSeconds`, `SurgeDecisionsTotal`, and `SurgePolicyRefreshesTotal`.
`RegisterDatabasePool(reg, db)` exposes live `database/sql.DBStats` gauges. Stage 8.5B.1 histograms expose ride creation, endpoint resolution, PostgreSQL transactions, event handling, outbox claims and age, authorization, persistence, Kafka handlers, and socket queue/write duration.

`StartProfiling(ctx, config.ProfilingConfig)` returns a private diagnostic shutdown function or startup error.

## Dependencies
`github.com/prometheus/client_golang/prometheus`, `go.opentelemetry.io/otel`, `go.opentelemetry.io/otel/sdk/trace`.
Private profiling additionally uses internal/config, net/http/pprof and runtime.
The pool collector reads `database/sql.DBStats` at scrape time and starts no polling goroutine.

## Invariants & Gotchas

`IdentitySessionEvents` counts fixed expiry/revocation/unavailable audit outcomes; `RecordAuthorizationDenial` records handler-level ownership/business denials. SDK VerifyIDToken in emulator mode performs an implicit status RPC, so its token-verification metric is not production local-crypto latency.


`IdentityTelemetry.ObserveIdentity` emits bounded stage/outcome counters and stage latency histograms for local verification, provider checks, account resolution and cache behavior. The HTTP boundary records denials and authentication latency before invoking long-lived handlers. No credential, account, phone, UID or session labels are added.

`matching_business_outcomes_total` uses bounded retry_scheduled/matching_failed labels. It counts persistence decisions inside a transaction; authoritative committed results require database verification.
Projection recovery exposes low-cardinality counters for pass outcome and records examined or repaired, plus duration by `spatial` or `demand`. IDs, sessions, and cells are never metric labels. A paged recovery pass must not set a global active-demand gauge from its page count.
Stage 8.3A exposes per-process WebSocket connection and offer subscriber health gauges plus bounded-outcome offer route counters. Alert when `offer_route_subscriber_healthy` is zero while the API remains serving traffic; no ride, driver, or session IDs appear as metric labels.
Location metrics use only `http`/`websocket` and fixed outcome names; no coordinates, H3 cells, driver IDs, or session IDs appear as labels.

Prometheus label values must strictly maintain low cardinality; never use user IDs, ride IDs, H3 cells, locality IDs, or timestamps as metric labels. Offer expiration backlog counts due PostgreSQL rows, and result labels use fixed outcome names. Outbox metrics expose pending count, oldest age, acknowledgement duration, retries, and fixed outcome labels. Surge decision and refresh metrics use fixed result labels.
Outbox claim age includes row insertion-to-claim time, including pre-commit time; it is not an exact commit-to-claim timer. Per-process histograms can be combined by buckets, but their p95 values cannot be added to calculate end-to-end p95.

Stage 8.5B.2B adds `OutboxPollsTotal`, `OutboxEmptyClaimsTotal`, `OutboxClaimedTotal`, `OutboxDueAgeSeconds`, `OutboxEligiblePending` and `OutboxOldestEligibleAge`. They have no identity labels. Due age excludes intentional scheduling delay but can include precommit, lease or aggregate blocking; it is not precise commit-to-claim latency. Publication duration is the full synchronous producer call, including queue, requests, acknowledgements and retries. Gauge samples are per-process observations, not an additive global backlog.

`DiscoveryWorkTotal` records fixed kind/backend labels for inspected/transferred/duplicate identities, cells, GEO rounds, logical Redis calls, authorization batches and collected candidates. `DiscoveryOutcomesTotal` records fixed termination/backend categories. Logical adapter calls exclude script-cache fallback, transport retries and commands executed inside Lua; they are not measured wire round trips or server CPU work. Failed attempts retain existing matching error metrics and do not contribute successful outcome counters.

Stage 8.5B.3 readiness contract:

`StartProfiling(ctx, config.ProfilingConfig)` is disabled by default, owns a private literal-loopback listener/mux and returns a bounded shutdown function. CPU/heap/allocs/goroutine/mutex/block capture is opt-in, with duration and sampling bounds; public API/probe routers expose no pprof handlers. See docs/runbooks/stage_8_5b_profiling.md for private capture, overhead and disposable query profiling.

## Human-Approval Required
No.

## Related ADRs
ADR-0022 (Observability Strategy), `docs/04-development/13.OBSERVABILITY_DEVELOPMENT.md`.

## Known Issues / Tech Debt
OTel collector endpoint is optional; traces drop silently if unconfigured.
