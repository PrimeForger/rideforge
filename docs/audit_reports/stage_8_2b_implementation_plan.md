# Stage 8.2B implementation plan

## Audit

- `ride_driver_offers` has a stable `(ride_id, driver_id)` identity and an `attempt` value equal to the claimed matching generation in the current matching path, but no deadline. Offer insertion and `driver.offered` outbox insertion already share a PostgreSQL transaction.
- `TimeoutScheduler` starts its Redis timer only after consuming `driver.offered`. Its poller removes an expired sorted-set member before creating a `driver.timeout` outbox row, ignores Redis and outbox errors, and cannot recover after Redis key loss. This is the confirmed timeout-loss scenario.
- Acceptance locks the ride, then conditionally changes an OFFERED row, but currently checks no deadline. The raw timeout handler marks an offer without checking affected rows, calls Redis while a database transaction is open, and emits a retry even for stale or duplicate timeouts. Redis timeout keys are driver-offer keys grouped by ride; no independent ride-level deadline was found.

## Design

1. Add required `expires_at TIMESTAMPTZ NOT NULL` to `ride_driver_offers` and a partial deadline index for OFFERED rows. The existing composite key identifies an offer and `attempt` is the generation token. Offers get a database-clock deadline in their insertion transaction, using the server-selected offer duration.
2. Acceptance rejects an offer whose deadline has passed. Acceptance and expiration both lock the ride first and conditionally transition the offer. Acceptance committed first wins; expiration committed first makes acceptance unavailable.
3. Replace Redis polling as the authority with a bounded PostgreSQL worker. It scans due OFFERED rows and processes each in a short transaction: lock ride, conditionally mark the offer TIMEOUT, insert `driver.timeout.processed` outbox event, and insert one generation-tagged `matching.retry` only when the last pending offer of the current generation expires while the ride is MATCHING.
4. Redis reservation cleanup happens after the database transaction and is best effort. TTL and existing recovery mechanisms bound stale Redis state. Kafka publishing remains the existing outbox worker's responsibility; its failure leaves rows unpublished.
5. Remove Redis timer scheduling and raw `driver.timeout` handling. `matching.retry` requires a positive generation and the matching claim verifies it under the ride lock, so delayed events cannot start a newer attempt.
6. Poll interval and batch size are configurable, positive, and bounded. Scans and individual offer transactions have five-second context deadlines. Metrics cover expired backlog, successful transitions, failures, delay, and stale/duplicate signals without IDs as labels.

## Boundaries and verification

- PostgreSQL offer and outbox writes are atomic, while the ride row is locked for eligibility. No Redis call, Kafka publish, or backoff occurs inside an expiration transaction. Candidate discovery in matching remains a known separate transaction-duration issue.
- Migrations 000007 and 000008 assume an empty prelaunch database: 000007 adds the required deadline; 000008 builds the partial index concurrently in a separate migration because `golang-migrate` executes a multi-statement file in one transaction. Reverse them only on a disposable database.
- Test database-clock deadlines, acceptance on either side of the race, duplicate schedulers/events, stale generation, multiple offers, rollback on outbox/DB failure, restart with overdue offers, Redis loss/unavailability, and unpublished outbox during Kafka outage. Run migration up/down/reapply, sqlc regeneration, real PostgreSQL/Redis/Kafka checks, full Go tests, vet, coverage, Linux race tests, workflow lint, and diff checks. Record any unexecuted scenario separately.
