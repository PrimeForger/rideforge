# Stage 8.5B.2E consolidated verification and optimization acceptance

Date: 2026-12-07. Local synthetic evidence only. Native coverage and Linux required-service
races both passed; the accompanying check summary records passes and exclusions.

## Verdict and scope

**Stage 8.5B.2E: COMPLETE â€” LOCALLY VERIFIED**, subject to the explicit measurement
qualifications below. **Stage 8.5B.2: accepted for the tested bounded dispatch
scope, with qualifications; unconditional acceptance of every numerical target
is not established.** Sustained full-lifecycle Stage 8.5B.3 testing is **BLOCKED**.
No Stage B.3 workload, production capacity or production-readiness claim is made.

All 90 principal rides received socket offers and reached independently observed
PostgreSQL assignment. Pooled first-offer p95 was328.487 ms at50 drivers and
317.176 ms at100 drivers. No lost ride, unauthorized offer, conflicting assignment,
principal pool wait or normal-business Kafka retry/DLQ increment was observed.
There was one unattributed GPS transport failure among6441 moderate requests.
Exact eligible outbox wait remains unmeasured: its broader due-age proxy reached
the100â€“150 ms bucket at moderate load, so the strict <100 ms target is unproven.
These qualifications do not justify another optimization cycle in this task.

The implementation plan was defined before the principal runs. No production Go,
SQL, schema, dependency, workflow or deployment configuration was changed in E.
The original uncommitted B.1â€“B.2D implementation remains intact: the472-file before
manifest and preservation check identify only three changed existing measurement
files, no missing file, no production change and no changed historical artifact.
New E-only tooling/tests/docs are listed below. No repository function was removed.

## Current source, architecture and configuration

Branch staging, HEAD4e2e0e857086454917d6964bc659fd4a8fd4a199 plus the preserved
uncommitted changes; HEAD alone does not identify this implementation. See
`stage_8_5b_2e_source_before.json`, `stage_8_5b_2e_preservation_check.json` and
`stage_8_5b_2e_artifact_manifest.json` for source/artifact identities.

Actual HTTP transport is Go net/http, not the Fiber mentioned in the task's
historical architecture description. Domain decisions remain independent of I/O;
application orchestration uses existing ports, adapters own SQL/Redis/Kafka, and
bootstrap owns composition. Existing documented SQL transaction contract
exceptions were preserved, not expanded. No new policy engine or scheduler.

| Accepted correction | Current source and fresh verification |
| --- | --- |
| A: normal contention and owner-safe cleanup | `driver_locker.go` normalizes NX miss; `matching_engine.go` skips and continues; unique UUID acquisition owner and atomic compare/delete protect newer owners. Real adapter, rollback/TTL/replay tests and actual cross-worker burst passed. |
| A: durable bounded matching | Ride policy persists five **total** business attempts,10000 ms retries and PostgreSQL-clock120-second deadline; positive/empty attempts count. Repository claims and processed markers fence replay. Existing expiration worker independently terminates due rides; offer/acceptance/delivery cap against the ride deadline. Runtime no-grant, restart and deadline/cancel probes passed. |
| B: publication | Producer BatchSize1, synchronous RequireAll. Relay polls100 ms, failures2s; claim lease30s, publish context10s. Aggregate order, due times, claim-token finalization and broker ACK remain authoritative. Broker interruption and relay child deaths passed. |
| C: bounded ownerless discovery | Shared H3/GEO raw200, transfer800, cell operations150, four GEO rounds, resolution8, two-second discovery allowance; accepted-location/distance/freshness refinement, deduplication and batched grants precede ranking. Sparse/mixed_far/GEO rank51 and finite-budget tests passed. This is finite recall, not exhaustive geographic coverage or a bound on Redis internal server work. |
| D: transaction reliability | Single ride transaction retained during discovery/reservation. Redis ContextTimeoutEnabled applies deadlines to socket I/O; known rollback triggers owned cleanup, unknown commit retains advisory reservations for TTL/replay. Fresh lost-commit-ACK, deadline, pool/contention tests passed. Discovery timeout is not a whole-transaction deadline. |
| Geographic separation | H3/Redis discovers proximity; PostGIS resolves configured boundaries; route policy determines serviceability; durable grants determine driver eligibility; PostgreSQL transactions authorize offers/assignment. Two synthetic markets use the same matching code and shared infrastructure. No geographic worker ownership. |

Go1.25.3; PostgreSQL15.13/PostGIS3.5.2 (image15-3.5), Redis7.4.4,
Redpanda24.3.10. Dedicated `rideforge-acceptance` project ran two APIs and two
workers with shared dependencies and two Kafka partitions. Each app pool remained
10 open/5 idle, PostgreSQL max_connections100; reservation TTL20s. Offer scans1s,
heartbeat10s, surge30s, H3/demand reconciliation300s, all enabled. Migration chain
000001â€“000008 was applied cleanly; historical Stage8.5A's000012 predates the
documented consolidation into000006, followed by B2A000007/policy000008. No E
migration or old-version compatibility path was introduced. Matching policy values
remain the approved provisional prelaunch policy, not a production rider promise. Deployment requires
the current migration8-compatible binary; no runtime rollback is needed for E.

Environment artifacts record sanitized effective settings, actual images/app
binary hash and host inventory. Windows11 Pro/i7-1165G7,4cores/8logical processors,
about19.75 GiB visible host RAM; Docker VM8CPUs/about9.59 GiB RAM, no per-container
quotas (Redpanda command smp1/memory1G). Other apps/containers remained present.
Generator and Docker shared this machine; results are not isolated hardware sizing.

## Workloads and measurement boundaries

Principal plan: three fresh-volume50-driver trials,10 rides at5/min each; three
fresh-volume100-driver trials,20 rides at10/min each. Two markets, same geometry
(seed modulo100=1),10s warm-up,120s measured window,5s GPS cadence. Never recycle
BUSY drivers. Nominal GPS rates10/20 per second decline as successful acceptance
HTTP202 removes drivers from this ONLINE-only GPS workload; actual rates follow.

Normal precompiled Go executable was built before the timed runs; no compiler,
coverage or race suite ran during principal/background measurement. Principal
executable SHA25680422FB50CE278CB996FD0016E646D7CF92121A6A4E97388389CEF1519FF22A0.
Later fault-only readiness-barrier correction produced
E36FB027036554502D3C3CA1D4B316CB656AE2F8E56FB4C8375E0E90030446FC: the prefault
metrics scrape now completes before Ready, so pausing workers cannot hang it.
Ordinary performance execution is identical; correctness probes used the latter.

Measurement version2 fixes independent attempt/completion counter boundaries
that could report more GPS successes than attempts. A bounded100000-entry
request-start cohort records status/duration; scheduling stops then outstanding
five-second-bounded requests drain. Setup, initial GPS and periodic measured GPS
remain separate. Scrapes begin after warm-up. Two new tests first failed to
compile before the collector implementation, then passed; race tests exercise
bounded concurrent collection. No request bodies/tokens are retained.

Timing is process-local monotonic requestâ†’first received socket offer; assignment
is a later SQL observation (nominal100ms polling plus scheduling/query error),
not an exact commit timestamp. ACK write completion is not server ACK processing
or authoritative acceptance. Go omitempty removes valid zero ACK durations on
coarse clocks; the analyzer retains those zero samples for version2 and never
invents them for older versions. No p99 or sums of component percentiles.

Pooling rejects different supply/scenario/geometry/configuration/window/source/
measurement versions. Only three equivalent trials within each level are pooled.
Raw JSON/JSONL and the run index retain seeds, scheduling, source, resources and
outcomes. Zero observation drops and no principal counter resets occurred.

## End-to-end workload results

Durations are ms. Actual GPS/s counts accepted measured-start-cohort requests;
actual rides/min is authoritative completed assignments / measured time. Offered
ride rates were5/min and10/min respectively; all scheduled rides were created.

| Workload / seed | Drivers | Actual GPS/sec | Actual rides/min | Successful offers | Assignments | Offer p50 | Offer p95 | Failures |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | --- |
| small_run1_verified/3001 |50|8.867|5.000|10/10|10/10|299.309|326.096|0 GPS;0 rides |
| small_run2/2101 |50|8.867|5.000|10/10|10/10|225.709|329.011|0 GPS;0 rides |
| small_run3/2201 |50|8.883|5.000|10/10|10/10|283.884|323.786|0 GPS;0 rides |
| moderate_run1/2301 |100|17.925|10.000|20/20|20/20|232.950|325.074|1 GPS;0 rides |
| moderate_run2/2401 |100|17.867|10.000|20/20|20/20|195.472|312.559|0 GPS;0 rides |
| moderate_run3/2501 |100|17.875|10.000|20/20|20/20|258.618|301.966|0 GPS;0 rides |
| background_cycle/2701 |50|8.800|2.000|11/11|11/11|265.907|340.497|0 GPS;0 rides |
| **Pooled small** |50|8.872|5.000|30/30|30/30|269.725|328.487|0 GPS;0 rides |
| **Pooled moderate** |100|17.889|10.000|60/60|60/60|232.670|317.176|1 GPS;0 rides |

Principal GPS totals3194/3194 and6440/6441. The moderate_run1 transport failure
started09:02:38.2879701Z, ended09:02:38.295249Z,7.279ms/status0. It was not a
timeout, shutdown cancellation or ineligible422. The harness retained only the
`transport` category, so the underlying cause cannot be established; do not infer
Redis failure or claim100% GPS success. Per-trial containers were reset, so that
trial's application logs are unavailable. Preserve this reliability qualification
and add bounded error subtype/correlation before larger loads. No material
unexplained dispatch latency regression was observed.

Background_cycle is a separate330s diagnostic,11rides at2/min, not pooled. Both
workers recorded successful startup and scheduled300s spatial/demand cycles,
with heartbeat/surge/offer loops active. All11 assignments and2904/2904 GPS
succeeded; offer p95 340.497ms, no pool waits. Redis total_error_replies increased
by3 in this diagnostic; INFO does not identify commands/causes. Do not label
these as known infrastructure failures or silently erase them: no matching/GPS
failure or business DLQ resulted. Principal Redis error-reply deltas were zero.

Optional500-driver/100GPS/s/50rides-min level was **not attempted**: moderate
available host memory minima were1016,904,974 MiB, below the predeclared2GiB
headroom guard. This does not demonstrate application saturation or a500-driver
capacity ceiling. `stage_8_5b_2e_launch_guard_decision.json` retains the decision.

## Historical performance comparison

| Metric | Historical baseline | Optimized historical result | Final consolidated result | Observation |
| --- | --- | --- | --- | --- |
| First-offer p50/p95 | B1:4868/4890ms,15rides | B2B:261/319ms,15rides | Small269.725/328.487ms,30rides; moderate232.670/317.176ms,60rides | Descriptive consistency with subsecond optimized path; small distributions differ. |
| Corrected-policy baseline | B2B prechange:6900/6940ms,5rides | Producer-only p95 about2813ms; B2B final319ms | Same current BatchSize1/100ms settings | Supports historical publication diagnosis; E changes no production knobs. |
| Discovery/transaction clean p95 | B2C288ms,5rides; B2D323ms,5rides | Prior stages' fresh dense samples | Per-run301.966â€“329.011ms principal | No material dispatch regression; not an identical repeated experiment. |
| Assignment observation p95 | B1 separate100-driver trial8980ms,10rides | B2B439ms,15rides | Small437.630ms; moderate442.183ms | Polling observation, not precise commit time. |
| Idle relay client SQL attempts/s | Original2s polling about1.8/s | B2B100ms polling36.3/s |39.19/s | Accumulated idle cost persists; source counter and timing boundaries matter. |

Historical B1â€“D raw files are unchanged. Older trials generally used5s warm-up,
60s windows and older GPS bookkeeping; current10s/120s/version2 results must not
be pooled with them or used for a causal percentage-improvement claim.

## Interfaces and latency targets

Small/moderate ride HTTP p95 was29.748/25.030ms; accepted GPS21.692/43.904ms.
Acceptance HTTP p95 was11.750/37.754ms, distinct from442ms observed assignment.
Setup online/session/initialGPS distributions remain in the summary and raw
request observations; setup is not steady-state throughput. Receiptâ†’ACK-write
p95 was0.657/0.627ms (30/60samples; many clock-quantized zero values).

Existing delivery row readback for the final20-ride moderate run contains route,
socket-write and client-ACK timestamps. All20 had delivery/ACK and inactive
demand. Shared-VM route-attemptâ†’socket-write mean2.375ms/max5.986ms includes
registry, database, queue and write boundaries; it is neither Redis RTT nor
device receipt. See `stage_8_5b_2e_delivery_state_raw.json`.

| Metric | Provisional target | Measured p95 | Sample count small/moderate | Verdict |
| --- | --- | --- | --- | --- |
| Requestâ†’socket offer |<1000ms|328.487/317.176ms|30/60|Met in these samples |
| Ride HTTP |<300ms|29.748/25.030ms|30/60|Met |
| Accepted periodic GPS |<50ms|21.692/43.904ms|3194/6440|Met for accepted cohort; one transport failure excluded from success latency |
| Matching timer |<300ms|â‰¤50/â‰¤50ms histogram buckets|30/60|Met for measured timer, not a hard whole-transaction limit |
| Assignment observation |<2000ms|437.630/442.183ms|30/60|Met, includes SQL polling |
| Synchronous publication |<50ms|â‰¤5/â‰¤5ms buckets|210/420|Met |
| Eligible outbox wait |<100ms|Due-age proxyâ‰¤100/â‰¤150ms buckets|210/420|**Not established**; proxy also includes precommit/lease/aggregate blocking |
| Matching-only transaction |No invented target|matching.started handlerâ‰¤64/â‰¤64ms; generic all-txâ‰¤32ms|30/60handlers;270/540tx|Exact matching-only p95 unavailable; proxies are different populations |

Other component p95 buckets small/moderate: lookupâ‰¤5/5ms, rankingâ‰¤1/5ms,
authorizationâ‰¤2/4ms, reservationâ‰¤0.5/0.5ms, offer persistenceâ‰¤4/4ms,
socket queue/writeâ‰¤0.1/0.1ms. Histograms are coarse upper bounds, not exact
quantiles, Redis wire RTTs or aggregate end-to-end decompositions. The eligible
outbox target is a qualification, not evidence permitting polling optimization.

## Resource utilization and accumulated costs

Read-only sampler targeted5s; actual timestamps/collection durations are retained.
Principal summaries use23 fully contained collections per run, intervals about5s
and collection time roughly3â€“4s (some5s). Background has65 contained samples;
idle12. Values below are sample means, loaded means averaged across three equal
moderate trials. Docker memory differs from process RSS. CPU100%=one core;
hostCPU below is normalized across8 logical processors. These are not continuous
peak measurements and include observer/co-tenant cost. Idle followed fresh
readiness and can include startup/group/cache work; lower loaded PostgreSQL CPU
does not imply optimization reduced its work.

| Component | Idle CPU (one-core%) | Loaded CPU (one-core%) | Idle memory MiB | Loaded memory MiB | Other observations |
| --- | ---: | ---: | ---: | ---: | --- |
|api-1|0.002|1.715|11.24|28.79|Observed loaded CPU max13.39%; memory max34.45MiB |
|api-2|0.001|0.439|11.93|20.54|Observed loaded CPU max3.35%; memory max23.41MiB |
|worker-1|1.093|1.508|13.93|15.08|Observed loaded CPU max5.44%; memory max17.26MiB |
|worker-2|1.204|1.402|11.12|15.66|Observed loaded CPU max5.14%; memory max17.38MiB |
|postgres|5.711|3.644|64.22|82.63|Observed loaded CPU max8.57%; memory max85.76MiB |
|redis|0.978|2.087|8.25|9.86|Observed loaded CPU max5.24%; memory max16.67MiB |
|redpanda|1.936|2.678|329.83|330.59|Observed loaded CPU max13.73%; memory max335.20MiB |

Principal sampled hostCPU max75.94%/all8; generator max3.125%/one core and
about26MiB working set. Moderate host available memory reached904MiB. Low
container CPU therefore does not prove safe headroom for escalation. Per-role
Go heap, RSS, goroutines, GC/allocation counters and generator runtime snapshots
are retained in summary/raw; sampling cannot exclude short pauses or lock spikes.

Relay SQL call attempts: idle39.19/s, small40.30â€“40.38/s, moderate41.24â€“41.32/s,
background39.63/s across two workers. Idle1078/1078 claims were empty; one moderate
window had2147/2273 empty claims (94.46%). This counts backlog reads+claim calls+
finalizations using existing client counters, not all PostgreSQL statements,
query CPU or server I/O. Most cost remains polling rather than successful work;
extra workers can add that cost without obtaining Kafka partitions. No interval
or wakeup redesign was introduced. It is an explicit latency/cost tradeoff.

Redis server command rates were about267/s small and545â€“549/s moderate versus
1.38/s idle (observer/background included). INFO CPU/counter/network/memory/key
growth is retained; these are server command counts rather than network round
trips or a discovery server-work bound. No principal eviction/rejection/error
reply delta was observed. Normal reservation misses are zero in independent-supply
principal trials but45 in the separate overlapping-workload verification.

PostgreSQL snapshots found no blocked session; observed moderate transaction-age
snapshot max3.822ms and zero pool-wait increments. Final contained moderate
snapshot had100drivers/20rides/60offers/240outbox/280processed rows; another ended
at19rides because sampling precedes the final request. Later authoritative
readback verified all20. Database/table/buffer/temp/connection/lock counters are
raw evidence, not per-query plans. pg_stat_statements is absent and track_io_timing
off, so query-specific CPU/I/O/latency attribution is unavailable. Prior D's
two-second external-work lock occupancy and ten-way nested-read pool saturation
remain relevant future concurrency constraints; current serial-per-consumer
execution has at most two concurrent handlers. Fresh component tests reran them.

Sampled Kafka lag max1 in one small trial and0 in the other principal trials;
partition offsets and valid lag sample counts are retained. Five-second sampling
can miss short bursts. Final actual group was Stable/two members/zero lag with
offsets329/281; both DLQ partitions had high watermark0. No principal business
retry or DLQ increments. These observations do not establish unbounded throughput.

## Correctness verification and real failures

| Invariant | Scenario | Actual evidence | Result |
| --- | --- | --- | --- |
| PostgreSQL assignments/region grants |90 principal rides/two markets; explicit Stage85TwoMarkets |90/90 authoritative assignments, zero unauthorized rows; explicit regression passed |Pass |
| Candidate recall remains finite/correct |Sparse12drivers/2rides; mixed_far12/2; GEO-only rank51 51/1 |2/2,2/2,1/1 assignments; temporary H3 override restored |Pass |
| Cross-worker reservation progress |Queued6rides/36drivers, stable two-member group then real pause/resume |Worker matches5+1;45normal misses;6/6 assignments, no contention retry/DLQ |Pass; one GPS miss in this fault-style diagnostic |
| Durable no-supply |8nearby no-grant drivers |0offers, generation5 MATCHING_FAILED, inactive demand,136/136GPS |Pass;85s actual observation, not nominal45s |
| Persisted budget/restart |Actual SIGKILL of both workers after future retry committed |Same120s deadline/5attempts/10000ms interval before/after; finalgen5,4retryrows,1terminal event,0offers,160/160GPS |Pass |
| Independent deadline/cancellation |Explicit TestStage85BPolicyRuntime plus real PostgreSQL policy suite |Deadline terminates before future retry; cancellation prevents restart; offers capped and all attempts count |Pass |
| Delayed rows/order |Outbox order and delayed cancellation tests |Future head can delay same-ride notification; authoritative cancellation commits independently, stale retry is fenced |Pass for authority; timely public cancellation notification remains a product gap |
| Broker durability |Actual Redpanda stop6.228s |REQUESTED/gen0 plus one pending outbox during outage; restoredâ†’ACCEPTED/gen1,1/1assignment,56/56GPS |Pass; fault latency not pooled |
| Redis dependency failure |Actual Redis stop6.224s |Ridegen0 during outage; same persisted policy after restore, gen5terminal/4retries/1terminal event,224/224GPS; worker identities unchanged |Pass; no extra business attempt during failure |
| Socket/reconnect/session fencing |Explicit Stage84RealAPIWorkerOfferFlow and independent-process integration |Cross-API267.879ms offer, reconnect recovers pending offer, stale session409, authoritative acceptance |Pass |
| Reservation ownership/rollback/unknown commit |Real Redis adapter and PostgreSQL lost-ACK, transaction-outcome suites |Stale/expired owner cannot delete newer owner; known rollback cleanup; committed-ACK loss retains ownership and marker replay |Pass; ACK loss injection is distinct from actual process death |
| Outbox publication crashes/replay |Broker-backed relay child deaths before publication and after ACK, Kafka replay/DLQ tests |Real child processes killed, fenced lease recovery and ordered acknowledged replay |Pass |
| Deadline/assignment/final state |Actual final runtime database and broker |29ACCEPTED,4MATCHING_FAILED,1CANCELLED; zero active MATCHING/REQUESTED, conflicting assignments, generations above budget, missing offer owners, offers beyond deadline, premature finalizations or pending outbox |Pass for this fixture scope |

Correctness probes are separate distributions. Final runtime database includes
diversity/recovery/regression fixtures, not the90 principal rides removed by each
fresh-volume reset. Worker restart resets counters: use durable policy/event
readback and final broker records rather than invalid before/after subtraction.
Actual container interruption is not data-loss recovery: Redis shutdown may save
an RDB. Destructive Redis-data-loss opt-ins were not rerun and are not claimed.

## Verification commands, passes and exclusions

Full native required-service suite (PostgreSQL/Redis/Kafka flags all1) used a
separate disposable latency_tests database and internal linker on Windows:

```powershell
. .tmp/latency-test-env.ps1
$env:GOCACHE=Join-Path (Get-Location) '.tmp/go-cache'
go test -cover -ldflags='-linkmode=internal' -tags=integration -p 1 -count=1 -json ./... > .tmp/stage852e-final-cover.jsonl
go vet ./...
go vet -tags=integration ./cmd/api
docker build -f .tmp/Dockerfile.stage852b-race -t rideforge-stage85b2e-race:local .
docker run --rm --network rideforge-acceptance_default --env-file .tmp/stage852e-race.env -e GOMAXPROCS=2 -v rideforge-stage85b2e-race-cache:/root/.cache/go-build rideforge-stage85b2e-race:local go test -json -race -tags=integration -p 1 -count=1 ./...
docker compose --env-file .tmp/stage85b.env -p rideforge-acceptance -f docker-compose.stage84.yml -f docker-compose.stage85b.yml config --quiet
git diff --check
```

Private env files are local only; never put DSNs/tokens in reports/build contexts.
Linux image copied source only, Go1.25.3 with race toolchain, GOMAXPROCS2 to bound
test resource use. Dependency fixtures ran sequentially, not against each other.
Compile-only preparation (`-run '^$'`) is **not** a race-test pass.

Native coverage:349 test/subtest passes across29 packages with passing tests,
zero failures. Coverage varies substantially by package; no80% repository-wide
coverage claim (Kafka81%, outbox83.5%, PostgreSQL34.3%, Redis49%, config94.4%).
Full Linux required-service races also passed349 test/subtest checks across29
packages with passing tests, zero failures. Exact exclusions are in
`stage_8_5b_2e_check_summary.json`. Explicit deployed Stage84, two-market Stage85
and runtime-policy tests passed separately; benchmark opt-ins ran through actual
HTTP/WebSocket/Kafka. Generic-suite skips include those opt-ins, relay/worker child
helpers, two destructive Redis-restart opt-ins and packages without tests; none
count as passed. Fresh dependency suites exercise reservation, geography, offer
expiration, demand recovery, Kafka/DLQ, outbox and matching contention.

Vet, changed-Go gofmt, analyzer cohort/pooling/zero-duration checks, PowerShell
parser/required-Disposable guard, Compose and diff checks passed. No E SQL/schema
or workflow change: migration reversal/sqlc/actionlint gates are not applicable to
E; current clean migration8 and fresh database suites verify compatibility. No
remote CI was run. Earlier historical CI/gate claims are not new E evidence.

## Diagnostics, changed files and reproducibility

Preserved smoke seed1901 passed1/1. Initial small seed2001 passed10/10 and1064/1064
GPS, but PowerShell sampler ExitCode was null and wrapper stopped. Added explicit
sampler completion/handle handling and repeated the identical workload as3001
(same geometry); original diagnostic raw/resources/index remain and are excluded
from pooling. Early unquoted native `-test.v` flags failed argument validation
before a timed run and were corrected. The first queued contention run completed
6/6 with45misses but all matches landed on one worker; it remains diagnostic.
Verified repeat waited for two stable group members and obtained5+1 matches.
No application tuning or favorable sample removal was used to obtain results.

Existing measurement files changed: `cmd/api/stage85b_benchmark_integration_test.go`,
`scripts/stage85b-run.ps1`, `scripts/stage85b-analyze.py`. New E collector/test files:
`stage85b_observation_integration_test.go`, `stage85b_measurement_integration_test.go`.
New scripts: `stage85b-resource-sampler.py`, `stage85b-acceptance-analyze.py`,
`stage85b-acceptance-run.ps1`, `stage85b-acceptance-check.ps1`. Docs: this report,
predeclared plan, readiness report, E raw/summary/manifests, STATUS, performance
runbook, cmd/api README, discovery architecture cross-reference and session record.

Tracked runners reproduce the actual orchestration without overwriting historical
paths. Build app and normal test binary first; create private env from the existing
runbook; use a **new** workspace-relative output directory and explicit Disposable.

```powershell
go test -c -tags=integration -ldflags='-linkmode=internal' -o .tmp/stage85b2e.test.exe ./cmd/api
& scripts/stage85b-acceptance-run.ps1 -Disposable -Mode idle -OutputDirectory .tmp/new-acceptance
& scripts/stage85b-acceptance-run.ps1 -Disposable -Mode principal -OutputDirectory .tmp/new-acceptance
& scripts/stage85b-acceptance-run.ps1 -Disposable -Mode background -OutputDirectory .tmp/new-acceptance
python scripts/stage85b-acceptance-analyze.py --index .tmp/new-acceptance/stage_8_5b_2e_run_index.json
& scripts/stage85b-acceptance-check.ps1 -Disposable -Mode diversity -OutputDirectory .tmp/new-correctness
& scripts/stage85b-acceptance-check.ps1 -Disposable -Mode cross -OutputDirectory .tmp/new-correctness
& scripts/stage85b-acceptance-check.ps1 -Disposable -Mode worker -OutputDirectory .tmp/new-correctness
& scripts/stage85b-acceptance-check.ps1 -Disposable -Mode broker -OutputDirectory .tmp/new-correctness
& scripts/stage85b-acceptance-check.ps1 -Disposable -Mode redis -OutputDirectory .tmp/new-correctness
```

These commands reset only the fixed disposable rideforge-acceptance project;
they must not be pointed at production. Stage E actual runs used equivalent
temporary orchestration promoted into the tracked scripts. Optional launch mode
evaluates the predeclared resource guard before issuing requests. Full raw index
and summary are `stage_8_5b_2e_run_index.json` and
`stage_8_5b_2e_measurement_summary.json`; JSONL resources and all scenario/recovery
files share that prefix. Final SQL/group/DLQ evidence is
`stage_8_5b_2e_final_runtime_state.json`. Deployment/rollback changes are limited
to opt-in benchmark tooling/docs; no runtime setting or migration rollback.

## Capacity readiness

| Prerequisite | Current status | Evidence | Required action | Blocks sustained capacity? |
| --- | --- | --- | --- | --- |
| Authoritative reusable lifecycle |Missing|CompleteRide changes driver only; no arrival/start/completion commands/routes; active ride remains|Implement authorized ride-scoped atomic lifecycle and safe availability/event projection; replay/concurrency/failure tests|Yes |
| Validated scalable generator |Bounded short-run only|500drivers/100rides cap, one-use supply, sequential setup, burst GPS and serialized acceptance/SQL observation|Validate sustained shape, failure subtype/cohorts/offer-registration race and adequate independent headroom|Yes for sustained/higher levels |
| Profiling/query attribution |Incomplete|No private pprof/block/mutex capture or pg_stat_statements; periodic observer only|Prepare access-controlled opt-in profiles/query attribution and quantify observer cost|Yes for saturation/cost conclusions |
| Host/resource envelope |Guard failed|904MiB minimum available; Docker/shared laptop/co-tenants|Provide measured headroom/isolation and explicit resource/connection budgets before escalation|Yes for guarded500+ workload |
| Concurrency scaling |Current two serial consumers only|Two partitions, pool10/replica, nested reads and transaction-held external work|Review partition/handler/pool/background replica budgets before changing concurrency|Yes before scaling changes |
| Launch/Stage8 reliability/security |Not certified|Connected Pub/Sub gaps, public cancellation/authorization/issuer/push/real-market/backup/TLS and remoteCI gaps|Handle in the relevant separately approved stages|Not a blocker to this bounded local verification |

See [Stage8.5B.3 readiness](stage_8_5b_3_readiness_report.md) for exact source
findings, minimum corrections, order and proposed later workload matrix. Stage E
ends with qualified local optimization acceptance and a reproducible small-scale
baseline; it does not start lifecycle redesign, another outbox optimization,
horizontal scaling or Stage8.5B.3.


After all readbacks and gates, removed only the verified rideforge-acceptance
containers/network, its two labeled data volumes, the dedicated E race cache
and private E race env file. Unrelated containers, source-only reusable images,
original local env and historical/raw artifacts were preserved.
