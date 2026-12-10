# Stage 8.5B.2B repository audit

## Current execution path and effective settings

The baseline uses corrected migration 000008 policy: five total committed matching attempts, ten-second persisted business retries and a persisted 120-second deadline. The earlier migration-12 geographic sequence was consolidated into committed 000006; ownership 000007 and policy 000008 follow it. No version force or incompatible legacy database is used.

| Question | Source-grounded finding |
| --- | --- |
| Library/version | github.com/segmentio/kafka-go v0.4.50 in go.mod. Inspected its writer.go defaults and synchronous batch completion path. |
| Batch size/bytes/timeout | Producer.NewProducer leaves them unset: pinned Writer.batchSize=100, batchBytes=1048576, batchTimeout=1 second. |
| Sync and acknowledgement | Async=false, RequiredAcks=RequireAll, Writer.WriteTimeout=10 seconds. WriteMessages waits for batch.done or caller cancellation. A single short message waits for the incomplete-batch timer. |
| Metrics | outbox_publication_duration_seconds measures the complete PublishRaw call: batching, metadata/connection work, request/ack and retries. It is not network-only latency. Controlled WriterStats.BatchQueueTime and WriteTime separate queue versus produce-request timing, without claiming a complete cross-process trace. |
| Producer reuse | Bootstrap constructs one reusable producer per topic per process (ride.events, match.events, DLQ), closed through container shutdown. Hash partition keys use aggregate IDs; payload/event IDs are unchanged. |
| Dispatch hops | ride.requested, matching.started and driver.offered each cross a durable publication boundary before the first WebSocket offer. Acceptance adds a fourth boundary before assignment commit. |
| Polling | Worker.Start scans immediately, then uses a two-second ticker. Each RunOnce first reads backlog, then claims/publishes/finalizes up to 50 events sequentially. |
| Database round trips | Healthy relay: one backlog query per pass; one claim and one finalization per event, plus a final empty claim when drained. Failure release adds a query. Insertions separately take an aggregate advisory lock then insert. |
| Continuation | A successful publication immediately proceeds to another claim inside the pass. The per-pass cap is bounded; no batch-claim/concurrent-publication machinery exists. |
| Slow aggregate | A slow broker call blocks its publisher up to the caller deadline; another worker can process independent aggregates. One poisoned head blocks later events of its aggregate. |
| Future rows | ClaimNext checks PostgreSQL next_attempt_at and lease eligibility, then rejects any row with an earlier unpublished aggregate event. A future retry therefore also defers later same-ride notifications. |
| Claims | Short statement with FOR UPDATE SKIP LOCKED, random claim token and 30-second lease. Broker I/O occurs outside SQL transactions; finalize/release require current token and unexpired lease. |
| Late duplicates | An old writer may complete after caller timeout/lease takeover. Fencing prevents stale finalization, not every late Kafka write. Stable IDs and authoritative consumer idempotency remain necessary. Publication is at least once. |
| Runtime supervision | The supervised relay loop logs recoverable RunOnce errors and continues. Kafka consumer fatal exit/panic/unexpected loop exit signals the role supervisor. Readiness/dependency reachability does not establish low lag or acknowledged event progress. |
| Delayed business policy | Future next_attempt_at remains authoritative irrespective of poll frequency. Deadline enforcement is independent in the existing expiration loop. Cancellation changes SQL state immediately while ordered notification publication can wait. |
| Measurement gaps | No cross-process fetch-to-handler span or production replicated broker exists in the local stack. Existing insertion age includes intentional delay and precommit/clock effects. New database-clock due age excludes the intentional due interval but may include precommit, lease and aggregate blocking; it is not a pure polling-wait measurement. |

## Confirmed producer cause

A real-broker controlled comparison, with broker records read back, measured about 1000 ms of mean batch queue time with BatchSize=100 while produce requests were below a millisecond on average. BatchSize=1 removed that queue wait while retaining the same pinned library, synchronous calls, RequireAll, keys, deadlines and reusable writer. The first measurement attempt failed only because its output path was package-relative; the rerun used an absolute artifact path and passed. Raw evidence is retained in stage_8_5b_2b_producer_control_raw.json.

The fresh corrected-policy baseline completed 5/5 authoritative assignments and 569/569 measured GPS updates. Request-to-first-offer p50/p95 was 6.900/6.940 seconds over five rides. Historical measurements are not pooled with this binary. Additional unchanged-configuration instrumentation records due age and relay SQL call attempts before independent producer and scheduling comparisons.

## Selected direction

First change only producer BatchSize to one after recording the unchanged instrumented baseline. Then compare a bounded configurable 100 ms polling interval, preserving all claim/order/delay checks. Measure idle and loaded client-side relay SQL calls and container snapshots; do not describe those call counts as total server SQL query counts. Defer notification infrastructure and publication concurrency unless these changes fail to provide adequate measured progress. No matching, geography, pool, partition, acknowledgement or schema optimization is included.
