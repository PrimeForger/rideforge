# Matching Engine (`internal/application/matching`)

## Purpose
Provides driver offer delivery helpers, retry policy, ranking utilities, and PostgreSQL-backed offer expiration orchestration.

## Public Interface
`DriverOfferHandler`, `OfferExpirationWorker`, `NewOfferExpirationWorker`, `Ranker`, `RankingEngine`, `RetryPolicy`, `Candidate`, and `MaxHeap`. `OfferExpirationWorker.Start` polls until context cancellation; `RunOnce` performs one bounded scan.

## Dependencies
`internal/domain/events`, `internal/domain/outbox`, `internal/domain/ride`, `internal/ports`, `internal/config`, `internal/infrastructure/observability`, `github.com/google/uuid`, and `go.uber.org/zap`. The offer marker is injected through a consumer-owned interface.

## Invariants & Gotchas

The existing expiration loop independently scans persisted overall ride deadlines, including REQUESTED and zero-offer rides; it expires pending offers and writes one terminal outbox event under the ride lock. Expiration retries use the persisted ten-second interval.
Expiration returns the persisted reservation acquisition owner and uses it for advisory cleanup; it cannot remove a newer acquisition after TTL/reacquisition.
`DriverOfferHandler` calls the cross-process gateway after marking the driver offered. It does not write a Redis delivery status; routing publication and socket write are distinct observations, and PostgreSQL offer validity remains authoritative.

PostgreSQL offer deadlines determine expiration. The worker uses a ride lock and conditional offer update, then writes timeout and generation-tagged retry outbox events in the same transaction. Each offer transaction has a 5-second context deadline. Concurrent workers can inspect the same offer; only one transition commits. Redis reservation cleanup happens after commit, and failed cleanup does not undo the durable transition. Poll interval and batch size are bounded by configuration. `DriverOfferHandler` delivers an existing offer without creating a Redis timer.

## Human-Approval Required
Yes. Core matching algorithm, offer dispatch rules, and driver assignment logic.

## Related ADRs
ADR-0015 (Smart Dispatch & Stand Dispatch), ADR-0016 (AI-Assisted Dispatch Strategy), ADR-0020 (Idempotency).

## Known Issues / Tech Debt
Redis reservation cleanup can fail after expiration commits; its TTL bounds stale locks. The worker does not directly publish to Kafka. Sequential serial offers are used; parallel offer broadcast is planned for high-density surge tiers.
