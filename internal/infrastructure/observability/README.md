# Telemetry & Metrics Infrastructure (`internal/infrastructure/observability`)

## Purpose
Initializes OpenTelemetry distributed tracing and registers Prometheus metrics for HTTP, dispatch, Kafka, Redis, and surge decisions.

## Public Interface
`DriverLocationUpdatesTotal` and `DriverLocationUpdateDurationSeconds` expose fixed transport and outcome labels for GPS validation, ordering, eligibility, Redis failure, and latency.
`RealtimeWebSocketConnections`, `OfferRouteSubscriberHealthy`, and `OfferRouteEventsTotal` expose Stage 8.3A routing health and outcomes.

`InitTracing(...) func(ctx) error`, `Register()`, `RegisterWithRegistry(...)`, and Prometheus metrics including `OfferExpirationBacklog`, `OfferExpirationResultsTotal`, `OfferExpirationDelaySeconds`, `OutboxPending`, `OutboxOldestAgeSeconds`, `OutboxResultsTotal`, `OutboxRetryAttemptsTotal`, `OutboxPublicationDurationSeconds`, `KafkaEventsProcessedTotal`, `KafkaRetriesTotal`, `KafkaRetryExhaustionsTotal`, `KafkaDLQPublicationsTotal`, `KafkaOffsetCommitFailuresTotal`, `KafkaEventProcessingDurationSeconds`, `SurgeDecisionsTotal`, and `SurgePolicyRefreshesTotal`.

## Dependencies
`github.com/prometheus/client_golang/prometheus`, `go.opentelemetry.io/otel`, `go.opentelemetry.io/otel/sdk/trace`.

## Invariants & Gotchas
Projection recovery exposes low-cardinality counters for pass outcome and records examined or repaired, plus duration by `spatial` or `demand`. IDs, sessions, and cells are never metric labels. A paged recovery pass must not set a global active-demand gauge from its page count.
Stage 8.3A exposes per-process WebSocket connection and offer subscriber health gauges plus bounded-outcome offer route counters. Alert when `offer_route_subscriber_healthy` is zero while the API remains serving traffic; no ride, driver, or session IDs appear as metric labels.
Location metrics use only `http`/`websocket` and fixed outcome names; no coordinates, H3 cells, driver IDs, or session IDs appear as labels.

Prometheus label values must strictly maintain low cardinality; never use user IDs, ride IDs, H3 cells, locality IDs, or timestamps as metric labels. Offer expiration backlog counts due PostgreSQL rows, and result labels use fixed outcome names. Outbox metrics expose pending count, oldest age, acknowledgement duration, retries, and fixed outcome labels. Surge decision and refresh metrics use fixed result labels.

## Human-Approval Required
No.

## Related ADRs
ADR-0022 (Observability Strategy), `docs/04-development/13.OBSERVABILITY_DEVELOPMENT.md`.

## Known Issues / Tech Debt
OTel collector endpoint is optional; traces drop silently if unconfigured.
