# Application Orchestration Services (`internal/application`)

## Purpose
Coordinates domain use cases, manages transactional workflows, orchestrates dispatch, and delegates persistence and messaging to ports. Stage 7 Phase C adds locality coverage orchestration, per-locality surge calculation, and bounded policy snapshot refresh with base-fare fallback.

## Public Interface

`RideService.SetAuthorizer` installs authoritative principal-aware transaction checks at the composition root.
`RideService`, `MatchingEngine`, `EventRouter`, and DTOs. Feature-specific services are owned by `demand`, `driver`, `location`, `locality`, `occupancy`, and `surge` subpackages.

## Dependencies
`internal/domain/*`, `internal/ports`, `internal/application/events`, `internal/application/matching`, `internal/infrastructure`, `go.uber.org/zap`, `go.opentelemetry.io/otel`.

## Invariants & Gotchas

`RideService.SetAuthorizer` injects transactional account/ownership checks for principal-bearing creation and lifecycle commands. Account status is checked under row locks independently of cached HTTP evidence. Existing context-free internal/test calls remain trusted composition responsibilities; external handlers always require the authentication boundary.


Transactional event cleanup releases acquisition-owned reservations after known
rollback, but retains them when the transaction manager reports
`ports.ErrTransactionOutcomeUnknown`. The event still fails for Kafka retry;
a committed processed marker makes replay a no-op. TTL and durable offer expiry
recover retained reservations. A commit error is not proof that offers rolled back.

Matching policy is snapshotted per ride: five total business attempts, ten-second retries and a 120-second overall deadline. Late original requests skip non-REQUESTED rides. Process configuration cannot refresh these limits.
Zero-offer attempts commit a delayed generation-tagged retry or MATCHING_FAILED with its terminal outbox event. EventRouter cleans exact acquisition owners after transaction failure. Offline events leave advisory reservations to TTL. These decisions do not change PostgreSQL assignment authority; see ADR-0031.
Services execute use cases but never write raw SQL queries or Redis commands directly. Transactions must be managed through repository/transaction ports to maintain consistency. Dispatch assignment runs through pending-offer acceptance in `driver.DriverResponseService`. Demand projection failures are returned and remain unprocessed so redelivery or reconciliation can repair the projection. Surge resolution requires one active locality and a fresh valid policy; all unavailable or invalid inputs produce a 1.00x multiplier and a bounded-cardinality metric. Policy refresh atomically publishes a complete valid snapshot; any failed refresh retains the last known-good snapshot without advancing its success time, and the snapshot is unavailable after maximum staleness.
`RideService` and `EventRouter` depend on the transaction port rather than a concrete PostgreSQL manager. Some application services still import infrastructure observability, Redis, or geo packages; see Known Issues.
`EventRouter` marks malformed and unsupported events permanent. Transactional handlers insert their processed-event marker inside the authoritative PostgreSQL transaction. Side effect handlers check the marker before work and insert it only after success; failures remain replayable. The side effect check and Redis actions are not one atomic transaction, so duplicate delivery may repeat non-authoritative side effects.
Driver status side effects read the current committed PostgreSQL status revision and apply it through a Redis revision fence. A delayed ONLINE event cannot override a newer BUSY/OFFLINE projection; PostgreSQL-to-Redis propagation still has an eventual-consistency window.
Offer creation persists a required PostgreSQL deadline in the same transaction as `driver.offered`. The router requires a positive generation on `matching.retry`; generation-tagged timeout retries are fenced by `MatchingEngine` under the ride lock. Deadline expiration and timeout outbox writes are owned by `matching.OfferExpirationWorker`.
`RideService` resolves both endpoints through PostGIS and checks an explicit service-area route before inserting the ride and outbox event. `MatchingEngine` always reads the persisted pickup; it supplies a generic eligibility callback after each spatial lookup and rechecks an individual driver's durable grant in the offer transaction. `driver.DriverResponseService` independently validates current geography, route, and grant before acceptance commits. No market name or administrative-region branch belongs in matching.
Stage 8.5B.1 records local duration histograms around ride creation, endpoint resolution, event transaction work, authorization filtering, and offer persistence. These observations do not change transactional or geographic decisions.

Matching records bounded discovery work/outcomes after successful candidate search. Finite search exhaustion remains a business no-supply decision under the existing durable policy; actual discovery/authorization errors still roll back event processing. The regional grant callback remains batched, with authoritative offer/acceptance rechecks unchanged.

Stage 8.5B.3 readiness contract:

`RideService.AdvanceRide(ctx, rideID, authenticatedDriverID, next)` owns assigned arrival/start/completion. Constructor injection now includes DriverRepository. Ride -> driver -> transactional outbox lock ordering preserves assignment uniqueness. Exact-state replay returns without revision/event changes; completion replay never updates a later assignment. Redis availability is projected asynchronously from committed state. No matching deadline applies after acceptance.

## Human-Approval Required
Yes. Coordinates core transactional operations, driver locking, offer processing, and demand reconciliation.

## Related ADRs
ADR-0002 (Architecture Style), ADR-0015 (Smart Dispatch), ADR-0019 (Data Consistency), ADR-0020 (Idempotency).

## Known Issues / Tech Debt
`EventRouter` currently acts as a central hub; will split into dedicated consumer handlers per domain topic. No fare quote boundary currently consumes `SurgeService`; the multiplier remains available for the existing pricing integration point once that boundary exists.
Application services still have direct infrastructure dependencies, and repository ports expose `*sql.Tx`. These existing boundaries need a coordinated migration to adapter-neutral contracts.
