# Outbox Relay Worker (`internal/infrastructure/outbox`)

## Purpose
Background relay that claims pending outbox events from PostgreSQL and publishes them to Kafka with at-least-once delivery.

## Public Interface
`Worker`, `NewWorker(repo, producer)`, `Worker.Start(ctx)`, and `Worker.RunOnce(ctx)`.

## Dependencies
`context`, `internal/ports`, and `internal/infrastructure/observability`.

## Invariants & Gotchas
Claims only the earliest unpublished event for each aggregate. Each claim, failure release, and publication finalization is a short PostgreSQL statement; Kafka I/O runs outside a database transaction. The worker publishes at most 50 events per poll, starts immediately, then polls every two seconds. Kafka writes have a ten-second deadline within a thirty-second claim lease. Failed events receive bounded backoff and block only their aggregate. A Kafka acknowledgement followed by failed database finalization can replay the same envelope ID; consumers must be idempotent. A delayed Kafka write after lease takeover can create a late duplicate, so strict broker order under arbitrary delay is not guaranteed.

## Human-Approval Required
Yes. Relays transactional events to external message streams.

## Related ADRs
ADR-0012 (Outbox Pattern), ADR-0019 (Data Consistency & Transaction Boundaries).

## Known Issues / Tech Debt
The fixed polling and lease settings suit an initial regional deployment; tune from measured backlog and publication latency before increasing publisher count. A poison event remains pending for operator review rather than being skipped.
