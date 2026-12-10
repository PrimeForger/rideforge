# Stage 8.5B.2D verification report

Date: 2026-12-07. **COMPLETE — LOCALLY VERIFIED** for the documented synthetic
two-worker scope. Remote CI and production capacity remain unverified.

## Decision and production changes

Retain the existing single matching transaction for the tested two-API/two-worker
topology. Measurements establish healthy progress without pool waits, bounded
discovery failure and proportional lock contention under Redis delay. Moving
discovery before the ride lock would need additional snapshot/revalidation and
attempt-accounting rules; durable multi-step claims would add persistence,
recovery and deployment protocols without demonstrated need here. Neither is
implemented. This is not a capacity claim or approval to increase consumer
concurrency.

Two independently reproduced reliability defects needed narrow corrections:

1. The pinned Redis client's default ignored socket deadlines. A real 1200 ms
   CLIENT PAUSE returned successful PING after **1283.421 ms** under a100 ms caller
   budget. Enabling its existing ContextTimeoutEnabled option produced
   `context deadline exceeded` after **100.615 ms**. Discovery's existing timeout
   now reaches socket I/O. Retry counts, pool limits and discovery budgets stay
   unchanged; this is not a new overall matching timeout.
2. The router released reservations on every transaction error, including an
   uncertain commit. The failing unit reproduction observed that release.
   `TxManager` now wraps commit errors with `ports.ErrTransactionOutcomeUnknown`
   while preserving their causes. The router still returns the error for Kafka
   retry, but retains reservations for TTL/durable-offer recovery. Known callback
   rollback still cleans the exact acquired owners.

Production files changed in this stage: `internal/ports/transaction.go`,
`internal/infrastructure/postgres/tx.go`, `internal/application/event_router.go`,
`internal/infrastructure/redis/client.go`. No production function was removed.
Six new targeted test files cover these paths and measurements. The existing
policy runtime test accepts an optional fixture seed, default407 unchanged, to
reuse a fresh no-grant market. Package READMEs, ADR-0019, the audit/plan, runbook,
status/session and raw evidence accompany the change. No SQL, schema, producer,
polling, partition, ranking, geography policy or transaction restructuring change.

## Actual transaction, ownership and lifecycle guarantees

See the audit report's28 answers and current source references. The router starts
the transaction and inserts the processed marker before matching. Claiming locks
the ride, verifies state/generation/pending offers/persisted budget and increments
the generation. Route/area share locks are held during discovery; selected grant
locks precede reservation. Discovery, nested pooled authorization reads, ranking
and reservations retain the main connection and ride lock. Offer/owner/outbox and
marker commit together. Callback rollback consumes no business generation.

Real PostgreSQL commit followed by injected acknowledgement loss retained an
actual Redis owner; replay found the committed marker and did not duplicate the
transition or outbox event. A separate real rollback removed its marker and owned
reservation. A deferred PostgreSQL constraint failure at COMMIT preserved both
the unknown-outcome classification and original pq error. This conservative
classification can retain a reservation after a server-rejected commit, bounded
by remaining TTL. These are real commits/rollbacks with injected acknowledgement
loss, not a physical server/network ambiguity experiment.

Unique acquisition UUIDs, compare/delete release, persisted offer owners, stale
generation rejection, current grant/route checks and PostgreSQL assignment
uniqueness remain intact. Actual Redis stale-owner/expiry/release regressions and
authoritative acceptance/expiration race tests run in the dependency suites.
Valid pending offers prevent another matching claim; acceptance and expiration
serialize on the ride row. An earlier offer followed by route revocation is
rejected at acceptance. A grant revoked before final validation creates no offer.

Persisted five total attempts,10000 ms retries and the120-second deadline do not
reset. PostgreSQL-clock checks reject overdue offers/acceptance and cap expiry.
Independent deadline processing remains required for zero offers or unavailable
Kafka. Normal no supply commits durable work before acknowledgement; genuine
dependency failure rolls back and remains retryable. Demand remains active while
eligible and is removed through the version-fenced terminal projection.

## Controlled transaction and lock measurements

Final component evidence is `stage_8_5b_2d_contention_raw.json`; the earlier run is
preserved separately. Transport, PostgreSQL transactions and blockers are real.
The backend returns a deterministic empty candidate collection, with fixed
candidate fixtures only for grant/route/deadline cases. It uses the production
fallback's two-second context but does not substitute for the full H3/WS tests.
CLIENT PAUSE is a finite server response delay, not a network proxy or adapter
sleep.

| Redis response pause | Whole transaction ms | Ride-lock hold lower–upper ms | Result |
| --- | ---: | ---: | --- |
| None |35.835|29.406–35.835| Generation1, durable retry |
|100 ms|187.360|180.398–187.360| Generation1, durable retry |
|500 ms|534.190|528.307–534.190| Generation1, durable retry |
|1000 ms|1040.748|1035.458–1040.748| Generation1, durable retry |
|2500 ms, beyond search timeout|2022.525|2017.222–2022.525| Deadline error, rollback, generation0 |

| Concurrent operation during1000 ms pause | Client operation ms | Server lock-wait lower bound ms | Authoritative outcome |
| --- | ---: | ---: | --- |
| Cancellation |1099.504|1087.704| CANCELLED; no offer |
| Independent deadline worker |1745.849|1097.907| MATCHING_FAILED; no overdue offer |
| Route revocation |1077.045|1063.921| Earlier offer commits; subsequent acceptance rejects revoked route |
| Grant revocation before final grant check |5.553|0| Revocation commits during discovery; no offer |

The deadline fixture expires200 ms after insertion; the terminal update is
**1042.175 ms after its persisted deadline**, measured from database timestamps.
RunOnce latency also includes its scan and other work; it is not isolated commit
time. Cancellation is immediate only after obtaining the authoritative lock and
committing, not at request arrival. Future delayed retry rows can delay later
same-ride notifications, but do not prevent the authoritative cancellation.

Transaction clocks start after BeginTx; acquisition ranged0.518–1.819 ms in this
run. Claim-call timestamps bracket lock acquisition; the JSON's
`claim_lock_wait_ms` includes SQL execution and is **not** isolated lock wait.
Lower/upper hold bounds and `pg_locks.waitstart` observations avoid inventing an
exact lock timestamp. pg_stat_activity showed idle-in-transaction/ClientRead
during Redis delay; pg_blocking_pids confirmed each waiting operation. Finalization
in blocked cases includes the final lock-observation query and commit/rollback.
Per-process snapshots showed one held matching connection, two with a waiting
operation, zero pool-wait increments. They are snapshots, not continuous peaks.

The separate pool probe uses ten-open/five-idle limits and deterministic barriers:

| Independent component matches in one pool | Held at barrier | Pool waits | Summed wait ms | Wall ms | Infrastructure failures / committed generations |
| --- | ---: | ---: | ---: | ---: | --- |
|2|2|0|0|59.174|0 /2|
|10|10|10|19573.025|2065.399|1 /9|

The ten-way probe deliberately exceeds serial handler execution per worker.
One timed-out discovery freed a connection so remaining reads could complete.
The sum of concurrent waits is not wall time. No generation exceeded one. Nested
pooled reads are a demonstrated scaling limit, not evidence that today's actual
worker topology needs pool enlargement or a durable claim state machine.

## Four-process comparison and recovery

PostGIS15/3.5, Redis7.4.4, Redpanda24.3.10; two APIs/two workers, two partitions,
pool10/5, BatchSize1/RequireAll,100 ms relay polling, H3res8 and existing discovery
limits. All markets, riders, drivers, grants and sessions are disposable synthetic
fixtures. Drivers are not recycled through the incomplete completion lifecycle.

Fresh control images are retained Stage B.2C images; worker1 image digest
`sha256:91fd4044604a1a1d4663bd717c5edd470bfae5aa91eeb8915b11752cd8b762de`.
Fresh after images use the four production corrections above. Both dense trials
use50 drivers, two markets, five rides at5/minute, five-second warm-up/GPS and a
60-second measured window, equivalent physical coordinates and fresh volumes.

| Metric | Before seed1101 | After seed1201 | Interpretation |
| --- | ---: | ---: | --- |
| Offers / authoritative assignments |5 /5|5 /5| All requested rides succeed |
| HTTP creation p95 ms |72.632|26.969| Five samples; no causal claim |
| Ride-to-offer p95 ms |322.647|323.197| Essentially unchanged in this sample |
| Matching execution p95 bucket upper ms |100|100| Bucket bound, not exact percentile |
| matching.started handler p95 bucket upper ms |64|128| Includes pool acquisition/commit; not SQL-only or isolated transaction p95 |
| All PostgreSQL transactions p95 bucket upper ms |64|128|45 mixed-purpose transactions each; do not relabel as matching-only |
| Pool wait increments |0|0| No measured healthy pool pressure |
| Normal-outcome Kafka retries / DLQ increments |0 /0|0 /0| Failure protocol remains enabled |
| Unauthorized offer rows |0|0| Durable grants verified |
| Measured GPS successes/attempts |561/563|563/565| Two status0 transport misses each |

The transaction bucket increased; this is not hidden or claimed as an optimization.
Five rides, transport misses and local scheduling variability cannot establish a
significant regression or a performance guarantee. The initial diagnostic after
seed1001 also had one missed GPS update and offer p95370.164 ms; it is preserved,
not pooled. No compilers/correctness suites ran during the timing windows.
Earlier B1/B2A/B2B/B2C artifacts remain unchanged.

| Actual pipeline fixture | Result |
| --- | --- |
| Queued restart burst, seed1203,24 drivers/4 rides |4/4 assigned,84/84 GPS; all four matches happened on one worker after startup, so this alone is not cross-worker concurrency evidence. |
| Stable-group queued burst, seed1206 |4/4 assigned; workers3/1 matches;18 ordinary reservation misses;60/60 GPS; zero Kafka retry/DLQ/pool-wait increments. Workers were briefly paused/resumed to queue requests without restarting group membership. |
| Sparse seed1207 / mixed-distance seed1204 |2/2 assignments each;18/18 GPS each; zero unauthorized offers. |
| GEO-only rank51, seed1209 |1/1 assigned,150/150 GPS; H3 disabled only for disposable workers, then restored. |
| No grants, seed1210, both workers SIGKILL after durable scheduling |0 offers; final generation5 MATCHING_FAILED, inactive demand;160/160 GPS. Original deadline/max/retry persisted across restart. Counter resets invalidate naive workload metric deltas. |
| Targeted actual matching.retry Redis failure | Four-second response pause starts before a persisted retry is due. Server transaction age observed up to1962.247 ms; one matching.retry error and one Kafka retry. Final generation5, four retry rows, one terminal event, five matching markers, zero offers and unchanged deadline. The failed infrastructure attempt consumes no extra generation. |
| Stage8.4 cross-API flow / Stage8.5A two markets | Passed; cross-API offer398.416 ms in this regression, authoritative assignment verified. |
| Runtime deadline/cancellation policy probe | Passed: independent deadline failed generation1 before the future retry; cancellation remained CANCELLED at generation1 after delayed retry. |

Two earlier response-pause probes delayed projection/processing without reaching
matching's search timeout, and an initial recovery fault arrived after the target
transaction committed. Their raw files/snapshots are retained as diagnostics,
not timeout-failure proof. One disposable helper initially read `id` instead of
the API's `ride_id` response and was stopped/corrected. A fault workload's GPS
success/attempt deltas can straddle in-flight requests across the measurement
boundary (32/28 in one diagnostic); it is not used for throughput or success-rate
claims. The targeted failure evidence, not those diagnostic counts, proves retry.

Actual process kills cover committed retry recovery and the suite's relay child
processes before publication/after acknowledgement. They are distinct from
simulated commit-acknowledgement loss. No new multi-step execution protocol or
crash boundary was introduced.

Final independent inspection found no conflicting active assignments, target
terminal demand inactive at version7, a stable two-member consumer group with
zero lag, and high watermark zero on both fresh runtime DLQ partitions. See
`stage_8_5b_2d_final_state_raw.json`. Integration Kafka tests use separate topics;
their deliberate DLQ cases are not suppressed or described as zero-DLQ tests.

Additional comparison limits:

| Requested measure | Before | Retained design with corrections |
| --- | --- | --- |
| Exact matching-only runtime transaction p95 | Not separately available | Not separately available; labeled handler/generic histogram bounds above |
| Maximum observed controlled transaction | Not measured under equivalent fault |2022.525 ms under2500 ms Redis pause; rollback at search deadline |
| Ride-lock occupancy in that test | Not measured |2017.222–2022.525 ms |
| Observed cancellation lock wait | Not measured | At least1087.704 ms server wait;1099.504 ms operation |
| Deadline transition delay | Not measured |1042.175 ms after injected deadline |
| Connections held in component barrier | Not measured |2 at realistic two-way probe;10 at deliberate saturation; not continuous runtime peaks |
| Incorrect additional business generations | No claim from historical artifacts |0 in targeted failed-retry final accounting |
| Stranded tested recoverable executions | No claim from historical artifacts |0 in verified final outcomes |

These missing before values are explicit; no synthetic before/after transaction
optimization comparison is invented.

## Verification commands, failures and limits

All required-service suites use RIDEFORGE_REQUIRE_POSTGRES_TESTS=1,
RIDEFORGE_REQUIRE_REDIS_TESTS=1 and RIDEFORGE_REQUIRE_KAFKA_TESTS=1 against the
dedicated project's disposable dependencies and separate migrated integration
database. Native Go uses the existing internal-linker workaround; Linux provides
the race toolchain. Exact private DSNs are intentionally omitted.

```text
go test -cover -ldflags='-linkmode=internal' -tags=integration -p 1 -count=1 -json ./...
go test -ldflags='-linkmode=internal' -v ./internal/infrastructure/postgres -run '^TestMatchingTransactionRedisContention$' -count=1
go test -ldflags='-linkmode=internal' -v ./internal/infrastructure/postgres -run 'TestMatchingPoolPressureIndependentRides|TestTransactionManagerCommitErrorPreservesUnknownAndCause' -count=1
go test -ldflags='-linkmode=internal' -v ./internal/application -run '^TestCommittedAcknowledgementLossRetainsOwnerAndReplaysMarker$' -count=1
go test -ldflags='-linkmode=internal' -v ./internal/infrastructure/redis ./internal/application -run 'TestClientSocketHonorsCallerDeadline|TestTransactionCleanupRequiresKnownRollback' -count=1
go test -ldflags='-linkmode=internal' -tags=integration -v ./cmd/api -run 'TestStage85BPolicyRuntime|TestStage84RealAPIWorkerOfferFlow|TestStage85TwoMarkets' -count=1
go vet ./...
go vet -tags=integration ./cmd/api
docker run --rm --network rideforge-transactions_default --env-file .tmp/stage852d-race.env -v rideforge-stage85b2d-race-cache:/root/.cache/go-build rideforge-stage85b2d-race:local go test -json -race -tags=integration -p 1 -count=1 ./...
docker compose --env-file .tmp/stage85b.env -p rideforge-transactions -f docker-compose.stage84.yml -f docker-compose.stage85b.yml config --quiet
.tmp/sqlc-1.30/sqlc.exe generate
git -c safe.directory=C:/Users/user/projects/WorkSpace/rideforge -c core.whitespace=cr-at-eol diff --check
```

Runtime commands use `scripts/stage85b-run.ps1` with seeds/fixtures above; raw
files embed all driver/ride/rate/market/cadence/window settings. Seed1101 uses
retained control-image overrides, seed1201 fresh normal images. Cross-worker
and fault barriers use STAGE85B_READY_FILE/STAGE85B_RELEASE_FILE. The policy probe
uses STAGE85B_POLICY_RUN=1 and STAGE85B_POLICY_SEED=1210; deployment regressions
require RIDEFORGE_REQUIRE_STAGE84_TESTS=1. The performance runbook documents these
controls and the difference between component probes and real application flows.

Native required-service full coverage run passed **347 test/subtest assertions
across28 packages with passing tests**, zero failures. Coverage was27.1% for
application,34.3% PostgreSQL and49.0% Redis; no overall80% claim. Actual relay
subprocess deaths and real Kafka retry/DLQ tests passed. The final contention
measurement was rerun after adding the server waitstart/timestamp observations.
Vet, pinned sqlc generation with zero file-hash drift, Compose and diff checks
passed. No new migration means Stage D up/down/reapply is not applicable; workflows
are unchanged.

The final dependency-backed Linux run of `go test -json -race -tags=integration
-p 1 -count=1 ./...` passed **347 test/subtest assertions across28 packages with
passing tests**, zero failures, including the final waitstart measurement and
actual broker/subprocess tests. Twenty-nine package results were pass; packages
with no tests and optional entrypoints are separately listed as skips in the raw
summary. Native full coverage and Linux race gates therefore both passed, with
explicit runtime opt-ins verified separately.

The first full-suite run failed three application tests because an early version
of the new acknowledgement fixture closed its database before registered cleanup,
leaving overlapping synthetic geography. Cleanup order was corrected; the
dedicated integration database was recreated, and the full required-service run
then passed. The failed run is recorded in check_summary rather than counted as a
pass. The initial two deliberately failing reproductions are also separate from
the corrected verification.

Optional four-process, benchmark and runtime-policy tests skip in the generic
suite and were run explicitly above. Redis destructive restart tests remain
opt-in/skipped; helper child entrypoints skip in the parent and execute through
their subprocess parents. Packages with no tests are not test assertions.
The compile-only Linux preparation (`-run '^$'`) is not a race test pass.

Changed Go files are gofmt formatted. A repository-wide gofmt listing also found
pre-existing CRLF formatting differences in30 unrelated files; they were left
untouched. There is no new repository-wide formatting-success claim. Remote CI
was not run. See `stage_8_5b_2d_check_summary.json` for exact pass/skip names and
`stage_8_5b_2d_measurement_summary.json` for raw-workload aggregation.

## Deployment, rollback and remaining scope

No new persistence or deployment protocol is required. Current/new workers share
the same event, generation and reservation-owner contracts and schema000008.
Drain/replace workers normally; no key purge or migration is required. Rolling
back to a compatible older binary reintroduces ignored socket deadlines and
unknown-commit cleanup risk; drain in-flight work first. Do not roll back to a
binary lacking the persisted matching policy.

Connection counts in raw snapshots are observed values, not continuous peaks;
exact matching-only production transaction p95 is not available from the generic
transaction histogram. Lock bounds, isolated component clocks and separately
labeled event-handler buckets supply the actual evidence without summing p95s.
Pool stress above today's serial-consumer model is not a capacity test. Database
outages/long locks/stopped deadline workers can delay terminal visibility even
though overdue offers and acceptance are rejected. Redis reservation/pipeline
operations outside the search child context still rely on parent/default I/O
timeouts; there is no hard whole-transaction wall-clock deadline. None of these
limits is disguised as an SLA.

Geographic discovery, PostGIS resolution, operational serviceability, driver grant
authorization and PostgreSQL assignment authority remain separate. Ownerless H3,
finite discovery budgets, regional checks, demand reconciliation and outbox order
are unchanged. Stage8.5B.2E and unrelated lifecycle/latency optimizations were not
started. Final verdict: **COMPLETE — LOCALLY VERIFIED within this measured scope**;
retain the transaction architecture with the two reliability corrections and
revisit occupancy before increasing in-process matching concurrency.

Cleanup removed only the dedicated `rideforge-transactions` containers/network,
its PostgreSQL/Redpanda data volumes and Stage D race cache after evidence capture.
The private race environment file was deleted; unrelated projects and original
environment files were preserved. Source-only runtime/race images remain reusable.
