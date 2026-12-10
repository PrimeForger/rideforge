# Outbox Relay Worker (`internal/infrastructure/outbox`)

## Purpose
Background relay that claims pending outbox events from PostgreSQL and publishes them to Kafka with at-least-once delivery.

## Public Interface
`Worker`, `NewWorker(repo, producer, interval)`, `Worker.Start(ctx)`, and `Worker.RunOnce(ctx)`.

## Dependencies
`context`, `internal/ports`, and `internal/infrastructure/observability`.

## Invariants & Gotchas
Claims only the earliest unpublished event for each aggregate. Each claim, failure release, and publication finalization is a short PostgreSQL statement; Kafka I/O runs outside a database transaction. The worker publishes at most 50 events per pass, continuing immediately within that bound. It scans on startup, then waits for the configured interval (default 100 ms, bounded 50 ms–2 s). A failed pass waits two seconds; waiting is cancellation-aware. Kafka writes have a ten-second deadline within a thirty-second claim lease. Failed events receive bounded backoff and block only their aggregate. A Kafka acknowledgement followed by failed database finalization can replay the same envelope ID; consumers must be idempotent. A delayed Kafka write after lease takeover can create a late duplicate, so strict broker order under arbitrary delay is not guaranteed.
The relay records claim query time, insertion-to-claim age and publication finalization time separately. Claim age includes time before the creating transaction committed; it is a queue-wait proxy.
Database-clock due age excludes intentional future delay but can include precommit, lease and aggregate blocking. Eligible backlog counts due, claimable aggregate heads. Poll, empty-claim and claimed-row counters expose database polling cost. No notification channel or extra database connection is introduced; future retries remain governed by PostgreSQL time.

## Human-Approval Required
Yes. Relays transactional events to external message streams.

## Related ADRs
ADR-0012 (Outbox Pattern), ADR-0019 (Data Consistency & Transaction Boundaries).

## Known Issues / Tech Debt
Short polling trades idle SQL calls for latency; measure before increasing publisher count. Publication remains sequential per worker, and a slow write can delay independent work in that worker. A poison event remains pending for operator review rather than being skipped. See the Stage 8.5B.2B verification report for measured costs and limits.
