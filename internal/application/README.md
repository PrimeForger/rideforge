# Application Orchestration Services (`internal/application`)

## Purpose
Coordinates domain use cases, manages transactional workflows, orchestrates dispatch, and delegates persistence and messaging to ports. Stage 7 Phase C adds locality coverage orchestration, per-locality surge calculation, and bounded policy snapshot refresh with base-fare fallback.

## Public Interface
`RideService`, `MatchingEngine`, `EventRouter`, and DTOs. Feature-specific services are owned by `demand`, `driver`, `location`, `locality`, `occupancy`, and `surge` subpackages.

## Dependencies
`internal/domain/*`, `internal/ports`, `internal/application/events`, `internal/application/matching`, `internal/infrastructure`, `go.uber.org/zap`, `go.opentelemetry.io/otel`.

## Invariants & Gotchas
Services execute use cases but never write raw SQL queries or Redis commands directly. Transactions must be managed through repository/transaction ports to maintain consistency. Dispatch assignment runs through pending-offer acceptance in `driver.DriverResponseService`. Demand projection failures are returned and remain unprocessed so redelivery or reconciliation can repair the projection. Surge resolution requires one active locality and a fresh valid policy; all unavailable or invalid inputs produce a 1.00x multiplier and a bounded-cardinality metric. Policy refresh atomically publishes a complete valid snapshot; any failed refresh retains the last known-good snapshot without advancing its success time, and the snapshot is unavailable after maximum staleness.
`RideService` and `EventRouter` depend on the transaction port rather than a concrete PostgreSQL manager. Some application services still import infrastructure observability, Redis, or geo packages; see Known Issues.
`EventRouter` marks malformed and unsupported events permanent. Transactional handlers insert their processed-event marker inside the authoritative PostgreSQL transaction. Side effect handlers check the marker before work and insert it only after success; failures remain replayable. The side effect check and Redis actions are not one atomic transaction, so duplicate delivery may repeat non-authoritative side effects.
Driver status side effects read the current committed PostgreSQL status revision and apply it through a Redis revision fence. A delayed ONLINE event cannot override a newer BUSY/OFFLINE projection; PostgreSQL-to-Redis propagation still has an eventual-consistency window.
Offer creation persists a required PostgreSQL deadline in the same transaction as `driver.offered`. The router requires a positive generation on `matching.retry`; generation-tagged timeout retries are fenced by `MatchingEngine` under the ride lock. Deadline expiration and timeout outbox writes are owned by `matching.OfferExpirationWorker`.
`RideService` resolves both endpoints through PostGIS and checks an explicit service-area route before inserting the ride and outbox event. `MatchingEngine` always reads the persisted pickup; it supplies a generic eligibility callback after each spatial lookup and rechecks an individual driver's durable grant in the offer transaction. `driver.DriverResponseService` independently validates current geography, route, and grant before acceptance commits. No market name or administrative-region branch belongs in matching.

## Human-Approval Required
Yes. Coordinates core transactional operations, driver locking, offer processing, and demand reconciliation.

## Related ADRs
ADR-0002 (Architecture Style), ADR-0015 (Smart Dispatch), ADR-0019 (Data Consistency), ADR-0020 (Idempotency).

## Known Issues / Tech Debt
`EventRouter` currently acts as a central hub; will split into dedicated consumer handlers per domain topic. No fare quote boundary currently consumes `SurgeService`; the multiplier remains available for the existing pricing integration point once that boundary exists.
Application services still have direct infrastructure dependencies, and repository ports expose `*sql.Tx`. These existing boundaries need a coordinated migration to adapter-neutral contracts.
