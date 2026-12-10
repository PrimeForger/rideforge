# Stage 8.5B.2D implementation plan

Date: 2026-12-07. Initial plan preserved below. Execution completed within the
locally verified scope described in the verification report.

Preserve the existing worktree and all B.1/B.2A/B.2B/B.2C artifacts. The current
single transaction remains the control. No schema, consumer concurrency, pool,
outbox polling, producer batching or discovery budget changes are planned.

## Confirmed paths and hypotheses

The event router inserts its processed marker, claims the ride and increments
the business generation in one transaction. Matching holds the ride lock through
discovery, pooled eligibility reads, ranking, authorization locks, Redis
reservations and authoritative offer/outbox insertion. A callback failure rolls
back all PostgreSQL work. A commit error currently also invokes Redis cleanup:
this is unsafe when PostgreSQL committed but its acknowledgement was lost.

The pinned Redis client defaults to ignoring caller deadlines for socket I/O.
Measure this against real Redis with controlled response delay before changing
the adapter. Discovery's two-second context alone is not proof of a two-second
network bound. Reservations occur after that search context.

## Test-first corrections

1. Reproduce unknown-commit cleanup; distinguish unknown commit outcomes at the
   transaction port and retain reservations for TTL/durable-offer recovery.
   Confirmed callback rollback still cleans only owned reservations. Kafka must
   continue receiving the error; replay must use the committed processed marker.
2. Measure real delayed Redis I/O with a test-only proxy and cancellation. If
   caller deadlines are ignored, enable the client's existing context timeout
   option, without changing retry counts, pool sizes or introducing a protocol.
3. Use real PostgreSQL matching fixtures and deterministic discovery barriers to
   record transaction lifetime, lock hold/wait, pool occupancy and cancellation,
   independent deadline, grant and route behavior. Artificial adapter delays and
   actual network delays must be reported separately. Run 100/500/1000 ms and
   beyond-timeout cases. Independent-ride stress above actual Kafka concurrency
   is component evidence, not four-process capacity evidence.

## Decision criteria and verification

Compare measured healthy and degraded lock occupancy, cancellation/deadline
delay, pool waits and final authoritative state. Retain the architecture if the
tested two-worker topology has bounded recoverable behavior and adequate local
resource headroom; otherwise propose only the smallest demonstrated correction.
Do not move discovery outside the transaction without proving a safe claim and
attempt protocol. Document measured limits rather than inventing an SLA.

Run required-service PostgreSQL/Redis/Kafka regressions serially against disposable
fixtures, actual two-API/two-worker workloads, fault/restart probes, full Go tests,
coverage, vet, Linux races, Compose and whitespace checks. No skipped or previous
stage test is a new pass. Preserve exact commands and raw JSON evidence. Update
module documentation, ADR-0019 clarification, status and session record after
verification. No migration is expected. Rollback changes requires draining workers;
no new deployment protocol or persisted execution state is introduced.

## Executed decision

Retained the transaction boundary after real response-delay, blocker and pool
measurements. Both proposed reliability corrections were required and verified:
caller socket deadlines now take effect and unknown commit outcomes no longer
authorize reservation release. No migration, pool increase, consumer parallelism
or durable execution protocol was introduced. Required-service native coverage,
full dependency-backed Linux races, explicit four-process geographic/policy
regressions, actual worker-kill recovery and targeted Kafka retry evidence passed.
Before/after timing and diagnostic limitations are recorded without a claimed
latency improvement. See the verification report and machine-readable artifacts.
