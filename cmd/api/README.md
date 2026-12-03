# API Server Entrypoint (`cmd/api`)

## Purpose

Runs one explicit `api` or `worker` role with independent startup, readiness, and graceful shutdown.

## Public Interface

Executable entrypoint (`main()`). The API role serves REST and `/ws/driver`; both roles serve `/livez`, `/readyz`, and `/metrics` on `PROBE_ADDR`.

## Dependencies

Relies on `internal/bootstrap` for dependency injection, `internal/transport/http` for HTTP/WS routing, `internal/infrastructure/observability` for telemetry, `internal/infrastructure/kafka` for consumers, and `internal/infrastructure/outbox` for event publishing.

## Invariants & Gotchas

`RIDEFORGE_ROLE=api` starts HTTP/WebSocket, the Redis offer-route subscriber, and local surge refresh. `RIDEFORGE_ROLE=worker` starts Kafka consumption, outbox publication, offer expiration, heartbeat recovery, H3 reconciliation, and demand reconciliation. Worker offer routing uses Redis and the PostgreSQL offer reader; it does not require a local socket. The subscriber confirms its Redis subscription before API traffic starts and is closed on SIGTERM to interrupt a blocked receive.
An API listener bind failure also closes the subscriber before waiting for startup goroutines.

Readiness requires PostgreSQL and Redis checks, plus the API's active route subscription or the worker's Kafka topic metadata. Liveness is independent of transient dependency loss. Unexpected critical-loop exits fail the process. SIGTERM marks the process unready, cancels work, closes sockets or consumer, and waits up to `SHUTDOWN_TIMEOUT`. Uncommitted Kafka work and unfinished outbox claims remain replayable.

## Human-Approval Required

No. Operational startup glue; does not own business or financial logic.

## Related ADRs

ADR-0002 (Architecture Style), ADR-0014 (API & Service Communication), ADR-0022 (Observability Strategy), ADR-0024 (Configuration & Environment Strategy).

## Known Issues / Tech Debt

Both roles currently construct the shared dependency graph; only role-owned listeners and loops run. Matching still holds the ride transaction during external discovery.
