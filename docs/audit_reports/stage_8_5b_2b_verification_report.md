# Stage 8.5B.2B verification report

Date: 2026-12-06. COMPLETE — LOCALLY VERIFIED within the documented synthetic scope. Remote CI and production deployment have not run.

## Changes and evidence

The pinned kafka-go v0.4.50 synchronous writer waited for its default one-second incomplete-batch timer. `producer.go` now sets BatchSize=1. RequireAll, synchronous acknowledgement, aggregate hash keys, stable envelope IDs, reusable writers and ten-second write timeout remain unchanged. Controlled real-broker tests measured approximately 1000 ms mean queue wait with batch size 100 and sub-millisecond to low-millisecond calls with batch size 1; produce-request means were below one millisecond. Queue and request statistics are separate from the complete producer-call histogram. Raw data: `stage_8_5b_2b_producer_control_raw.json`.

The relay now scans at startup and waits a configurable 100 ms after each bounded pass, accepting OUTBOX_POLL_INTERVAL=50ms–2s. It continues immediately between successful claims within the existing 50-row pass bound. Recoverable pass errors wait two seconds; per-event failure backoff remains 1–60 seconds. Cancellation interrupts both waits. Claims remain sequential, token-fenced, database-clock, thirty-second leases with ten-second publication contexts. No database transaction spans broker I/O. No notification listener, additional connection, parallel publisher, batch claim, index or migration was introduced.

Added poll/empty-claim/claimed-row counters, eligible backlog gauges and a database-clock due-age histogram. SQL remains in queries/outbox.sql with sqlc-generated Go; repositories scan the added values. The due-age proxy excludes intentional future scheduling but can include precommit, lease and aggregate blocking. It is not an exact commit-to-claim or pure eligible-wait measurement. Backlog gauges are per-process observations, not additive global counts.

Changed production surfaces: Kafka producer; outbox worker; configuration and composition; outbox port result fields; PostgreSQL outbox query/repository/generated code; observability registration. Test/tooling changes add controlled producer comparisons, actual relay child-process kills, polling/backoff tests, runtime fault barriers and policy tests, resource sampling and analyzer output. Relevant package READMEs and runbooks describe these changes. Earlier Stage 8.5B.1/2A worktree changes and historical raw files were preserved.

## Comparable workload and measurements

All phases used non-race application binaries, two APIs/two workers, PostgreSQL/PostGIS 15/3.5, Redis 7.4.4 and Redpanda 24.3.10 in project rideforge-latency. Each phase reset only that project's volumes, applied migrations 000001–000008, used 50 drivers, two disjoint synthetic markets, five rides at five/minute, five-second GPS cadence, five-second warm-up and a sixty-second measurement window. PostgreSQL pools remained 10 open/5 idle per process; topics remained two partitions, one local replica. The host Docker memory limit reported 9.592 GiB. This is a small synthetic local workload, not replicated-broker durability certification, a capacity result or an SLA.

The first corrected-policy pre-optimization run (seed 401) assigned 5/5 rides, GPS 569/569, and measured offer p50/p95 6900.485/6939.619 ms. The instrumented baseline (402) added counters and due-age observation without changing scheduling/producer behavior: 5/5 assignments, GPS 568/569. That one unsuccessful GPS request remains unattributed and is retained as a measurement limitation. Producer-only (403) retained two-second polling: GPS 569/569. Final fresh trials (404–406) each assigned 5/5, GPS 563/563, 563/563 and 564/564. All achieved five created/assigned rides per minute over the measured window, with no censored/failed ride or unauthorized offer.

Times below are milliseconds. Final client percentiles pool fifteen rides; component quantiles combine process histogram buckets, never process percentiles. Final component bounds shown conservatively are the largest of the three trial bounds (35 publications, five matches and fifteen transactional handlers per trial).

| Metric | Fresh baseline (401; diagnostics 402*) | Producer only | Final optimization | Comparison |
| --- | ---: | ---: | ---: | --- |
| Ride creation p50/p95 | 16.953 / 34.976 | 19.220 / 630.346 | 17.592 / 45.616 | Small samples; producer-only HTTP outlier retained |
| Ride-to-offer p50 | 6900.485 | 2578.464 | 261.177 | 96.2% lower final |
| Ride-to-offer p95 | 6939.619 | 2813.487 | 318.814 | 95.4% lower final |
| Committed assignment p95 | 10046.883 | 2934.163 | 438.729 | 95.6% lower final |
| Full producer-call p95 bucket upper bound | 2500 | 5 | 5 | Queue timer removed; coarse histogram |
| Exact eligible outbox waiting p95 | unavailable | unavailable | unavailable | No precise commit/eligibility timestamp |
| Due-to-claim age proxy p95 bucket upper bound | 5000* | 2000 | 150 | Original 401 lacks this metric; 402 is diagnostic |
| Matching p50/p95 bucket upper bound | 25 / 50 | 25 / 100 | 25 / 50 | Core matching algorithm unchanged |
| Event transaction p95 bucket upper bound | 64 | 64 | 64 | Mixed transactional handlers, not isolated matching SQL time |
| Idle relay SQL call attempts/s, both workers | 1.806* | 1.769 | 36.293 | About 20x more idle relay queries |
| Loaded relay SQL call attempts/s | 2.997* | 2.716 | 37.016 | Short sampled windows, not whole-run server query rates |
| PostgreSQL pool-wait increments | 0 | 0 | 0 | Benchmarks and resource windows |
| Broker CPU, loaded snapshot | 0.36%* | 6.40% | 0.51% | Instantaneous Docker samples; not means/peaks |
| Successful assignments | 5/5 | 5/5 | 15/15 | Different sample sizes |
| Unauthorized offers | 0 | 0 | 0 | PostgreSQL validation |
| Observed Kafka handler retries / DLQ publications | 0 / 0 | 0 / 0 | 0 / 0 | No retry/DLQ series instantiated; no counter resets in these clean trials |

*The added baseline counters/due-age/resource measurements come from seed 402, with the one unsuccessful GPS request noted above; they are diagnostic observations, not a second clean quantitative baseline. Client latency comparison uses clean seed 401. Neither trial is pooled with the final samples. Final trial offer p50/p95: 251.042/282.042, 261.177/278.699 and 287.727/323.673 ms. Final pooled committed assignment p50/p95: 371.492/438.729 ms. No reliable p99 is claimed. Generator schedule-slip maxima were retained in raw files (including 27.827 ms in trial two). The producer change removed the largest independent delay: p50 fell about 4.32 seconds before polling changed. Short polling then removed about 2.32 seconds relative to producer-only. These differences are descriptive and do not add component p95s.

## Resource cost and design choice

The sampler counts relay client SQL call attempts using backlog-pass, claim and finalize counters, over approximately ten-second windows plus metric-scrape overhead. It does not count all PostgreSQL statements: pg_stat_statements is not enabled. Healthy idle behavior is bounded by two statements per pass per worker; the selected interval implies roughly forty/s before execution time, compared with roughly two/s at the old interval. Each pass remains capped and errors back off. A future retry is scanned but never bypasses database due-time predicates.

Loaded Docker snapshots (baseline / producer / final): PostgreSQL CPU 0.52/0.38/6.69%, memory 79.09/80.16/74.97 MiB; broker memory 329.7/330.1/329.7 MiB. Final idle PostgreSQL CPU was 2.27%, versus 0.34% baseline. Final loaded APIs used 20.48/17.16 MiB at 3.04/0.28% CPU; workers 13.20/18.80 MiB at 1.12/0.94%; Redis 8.547 MiB at 0.93%. Six raw idle/loaded sampler files retain all role snapshots. These point samples do not establish average/peak utilization or production headroom.

Fixed bounded polling meets the local engineering latency objective with a visible SQL cost. LISTEN/NOTIFY, adaptive waits and concurrent/batched claims add correctness and operational paths that this workload does not require. They remain deferred. One slow write can still occupy a worker up to its deadline; independent work can progress through the other worker. Sustained throughput is limited by the incomplete CompleteRide lifecycle and is not certified here.

## Durability, concurrency and actual process scenarios

- Existing real PostgreSQL/broker tests cover ordered same-aggregate dispatch events, concurrent independent publishers, acknowledgement before finalization, database-finalization failure and replay, lease recovery and a delayed stale publisher rejected at finalization. Late Kafka duplicates remain possible after lease takeover; the change does not claim exactly-once publication or absolute broker order under arbitrary delays.
- New TestBrokerActualPublisherProcessDeath actually kills a separate OS test process after a durable claim, both before publication and after synchronous broker acknowledgement. Recovery waits for the actual thirty-second PostgreSQL lease, then republishes with the same event ID and aggregate key. Broker reads verify one record before-publication recovery and two identical records after-acknowledgement recovery. Simulated finalize failure remains a distinct test, not described as a process kill.
- New polling tests cover startup scan, insertion during idle, a future row becoming due without a new event, no premature publication, bounded scan count, database failure backoff and prompt cancellation during normal/error waits.
- Four-process overlap (seed 410, one market, twelve drivers, two rides arriving 100 ms apart) completed 2/2 assignments. Three normal reservation misses were skipped; six authoritative offers were created, no unauthorized offer, no observed handler retry/DLQ. Offer p50/p95 214.356/232.836 ms. Distinct accepted drivers remain enforced by PostgreSQL.
- Actual broker shutdown: paused the real harness after supply readiness, stopped only the disposable Redpanda container, then released two HTTP rides. After approximately fifteen seconds, both events were attempted and still unpublished; both worker readiness probes returned 503. Restoring the broker recovered both rides to assignment. Raw evidence and workload are broker_outage_evidence.json and broker_recovery_raw.json. Both workers restarted during recovery, so metric deltas across this fault are invalid; GPS 106/108 and a transient backlog observation are retained. The first orchestration command was interrupted by PowerShell treating Docker progress stderr as an error; the follow-up restored the broker in a finally block. No counter-reset measurement is treated as zero.
- Actual worker shutdown: observed a future retry, SIGKILLed both dispatch containers, then restarted them. The snapshot had generation three, max five, retry 10000 ms and a fixed deadline. Final authoritative state was MATCHING_FAILED at generation five with the same persisted policy/deadline and inactive demand. No unauthorized offers were created. Worker restart counters are not valid comparative deltas.
- Runtime policy probe creates new rides through the two APIs in the no-grant synthetic market. It injects a past persisted deadline and observes the existing expiration worker terminate the ride and remove demand without consuming another attempt. A separate cancellation uses the existing domain/repository transaction while the real workers run; cancellation is effective before the retry due time and the later retry does not advance the generation or create offers. No cancellation HTTP endpoint exists. This probe does not claim immediate cancellation-demand notification; existing reconciliation remains responsible for that unsupported event path. The PostgreSQL regression separately confirms a cancellation notification cannot overtake an earlier delayed row.
- Required-service policy regressions verify five total positive/empty attempts, persisted 120 seconds/10000 ms, capped offers, deadline rejection at acceptance/delivery, independent deadline workers with/without offers, stale/duplicate event safety and owner-safe reservation cleanup. No matching policy, regional authorization, discovery/ranking or assignment transaction was modified in this stage.

## Commands and local gates

Commands run from the repository root. Service addresses/secrets came from ignored local files. All dependency suites set RIDEFORGE_REQUIRE_POSTGRES_TESTS, RIDEFORGE_REQUIRE_REDIS_TESTS and RIDEFORGE_REQUIRE_KAFKA_TESTS=1. Adapter tests used a separate migrated latency_tests database; runtime workloads used rideforge. Tests sharing synthetic PostgreSQL fixtures were serialized with -p 1.

| Check | Result |
| --- | --- |
| `go test -ldflags='-linkmode=internal' -p 1 -count=1 ./...` | Passed with real PostgreSQL, Redis and broker; outbox package 92.326 s, PostgreSQL 8.896 s, Kafka 24.468 s. |
| `go test -cover -ldflags='-linkmode=internal' -p 1 -count=1 ./...` | Passed with all three services required. Kafka 81.0%, outbox 83.5%, PostgreSQL 31.0%; low/zero-coverage packages remain. |
| `go vet ./...`; `go vet -tags=integration ./cmd/api` | Passed, including final observability registration review. |
| `go test -ldflags='-linkmode=internal' -tags=integration -count=1 -v -run '^(TestStage84RealAPIWorkerOfferFlow\|TestStage85TwoMarkets)$' ./cmd/api` with required Stage 8.4 flag | Passed: 1.09 s / 1.47 s; cross-API offer 251.2954 ms. |
| `go test ... -tags=integration -run '^TestStage85BPolicyRuntime$' ./cmd/api` with explicit STAGE85B_POLICY_RUN=1 | Passed, final strengthened probe 20.39 s; terminal failure observed while the retry was still future-dated. |
| `scripts/stage85b-run.ps1` | Baseline, instrumented baseline, producer-only, three final trials, overlap, broker recovery and no-supply worker recovery passed as described. |
| sqlc v1.30.0 `generate`, comparing hashes before/after | Passed: zero generated-code drift. |
| Final PostgreSQL coverage and vet after cancellation-test isolation | Passed with PostgreSQL/Redis/Kafka requirement flags loaded: 8.029 s, 31.0%. An earlier host-only invocation omitted the service environment and is not counted as a dependency gate. |
| Linux `go test -json -race -p 1 ./...` with real services | Passed after the test-isolation correction described below. Summary: 298 passing test/subtest events, 28 passing packages, no failures; one helper-entry skip and 25 packages without tests. Unchanged passing packages reused cache from the first dependency-backed run. |
| Compose validation / formatting / `git diff --check` | Passed. |
| Migration / workflow changes | No B2B schema/workflow change. Fresh benchmarks repeatedly migrated through 000008. Earlier uncommitted workflow changes belong to B2A. |

The producer configuration and polling bounds tests failed against old behavior before their corrections. An early producer comparison failed on a package-relative output path; another warm-up failed during new-topic metadata convergence. Absolute artifact paths and bounded metadata warm-up corrected those test issues; the complete Kafka rerun passed. The first runtime policy probe used an incorrect column name and the first barrier build referenced a nonexistent helper; both were test-authoring errors corrected before the successful runs. A host sqlc executable lookup failed; the actual pinned .tmp/sqlc-1.30/sqlc.exe generated successfully. An initial race-image command was rejected by automatic approval review over possible credential inclusion; a source-only Dockerfile explicitly copies Go source/migrations, with runtime credentials supplied separately. No approval control was bypassed.

Subprocess helper entry points and unrequested opt-in destructive variants may skip in the default suite; no skipped dependency test is counted as passed. Actual child-process-kill and four-process scenarios above are separate evidence. Windows external race linking remains unavailable; Linux supplies race evidence. Coverage includes low/zero-coverage packages and is not an 80% repository-wide claim. Remote CI has not run.

## Deployment and rollback

Use the migration-000008-compatible binary and existing schema/rows. No B2B migration or data rewrite is needed. Deploy the producer setting and OUTBOX_POLL_INTERVAL=100ms to workers; Compose exposes this environment value. No extra PostgreSQL connections are added. Startup scans durable backlog; graceful cancellation leaves unfinished leases recoverable, then existing writer shutdown closes resources. A broker outage leaves unacknowledged rows pending for bounded retries and lease recovery.

The old and new B2B binaries share event, lease and schema contracts; mixed polling/batch settings preserve fencing/order but provide mixed latency until rollout ends. This compatibility does not extend to pre-policy/pre-owner binaries. To reduce polling cost set OUTBOX_POLL_INTERVAL=2s, accepting slower scheduling. To revert producer behavior deploy the saved baseline-compatible binary with its original batching, retaining migrations 000007/000008. Do not delete pending rows, reset offsets, force migration versions, clear processed markers or weaken acknowledgements. Preserve the provisional per-ride policy on rollback.

Kafka consumer fetch/queue delay and lag during the measured clean windows were not captured as a reliable series; exact eligible scheduling p95 and total server SQL query volume remain unavailable. These are explicit measurement gaps, not estimated values. The local one-replica broker cannot establish production durability. No Stage 8.5B.2C recall or broad matching transaction change was included.

A separate post-recovery `rpk group describe matching-group --brokers redpanda:9092` snapshot showed a stable two-member group, offsets 122/130 and zero lag. Both ride.events.dlq partitions had log-start and high-watermark zero in a later broker snapshot. These are not continuous lag measurements of the earlier clean trials. Broker interruption/restart also caused two GPS requests to fail in that fault workload; the report does not call it a clean latency run.

The first complete Linux race run reported no data race but failed TestDelayedRetryDoesNotBlockAuthoritativeCancellation: it claimed an unrelated retained fixture row from the global outbox and incorrectly reported notification overtaking. The test now shadows outbox_events with an isolated temporary table on a single database connection, preserving real ride transactions and production SQL. Three repeated dependency-backed host executions passed before the complete Linux rerun. Production claim/order predicates were unchanged.

After saving results, removed only the rideforge-latency containers/network/volumes, its generated race-cache volume and the runtime-only race environment file. Historical artifacts and unrelated Docker projects were preserved.
