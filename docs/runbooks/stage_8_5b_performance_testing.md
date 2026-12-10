# Stage 8.5B performance baseline runbook

## Stage 8.5B.2D transaction measurements

Use the dedicated `rideforge-transactions` Compose project and fresh volumes for
before/after timing. Retained Stage 8.5B.2C images provide the control; the normal
project images contain the socket-deadline and unknown-commit cleanup corrections.
Keep all producer, polling, discovery, pool and partition settings unchanged.
Do not run compilers or correctness suites during timed workloads. Use seeds with
the same value modulo100 for equivalent physical coordinates, but distinct IDs.

Against a separate migrated disposable database and Redis instance, set all three
RIDEFORGE_REQUIRE_*_TESTS flags and run:

```powershell
go test -ldflags='-linkmode=internal' -v ./internal/infrastructure/postgres -run 'TestMatchingTransactionRedisContention|TestMatchingPoolPressureIndependentRides|TestTransactionManagerCommitErrorPreservesUnknownAndCause' -count=1
go test -ldflags='-linkmode=internal' -v ./internal/application -run 'TestCommittedAcknowledgementLossRetainsOwnerAndReplaysMarker|TestTransactionCleanupRequiresKnownRollback' -count=1
go test -ldflags='-linkmode=internal' -v ./internal/infrastructure/redis -run '^TestClientSocketHonorsCallerDeadline$' -count=1
```

Optional STAGE852D_CONTENTION_RESULT and STAGE852D_POOL_RESULT absolute paths
persist JSON. The contention fixture uses actual CLIENT PAUSE response delays,
the production fallback's two-second timeout and actual PostgreSQL transactions,
but deterministic empty discovery/ranking fixtures. It is component evidence,
not the full H3/WS pipeline. CLIENT PAUSE ALL affects the whole selected Redis:
never target shared/live infrastructure or overlap other Redis tests/workloads.

Transaction clocks start after BeginTx, acquisition is timed separately, and
claim-call start/end bracket ride-lock acquisition. The JSON lower/upper hold
bounds include finalization; no summed component p95 is presented as a transaction
p95. pg_stat_activity state, wait event, transaction age and pg_blocking_pids
establish actual blockers. DBStats snapshots are not sampled peak connection use.
The ten-way component pool probe deliberately exceeds the current serial handler
per worker; pooled wait duration is summed across waiters, not elapsed wall time.

Simulated lost acknowledgement commits real PostgreSQL state and checks actual
Redis ownership plus processed-marker replay. It does not certify a physical
ambiguous network partition. Failed commit classification also preserves the
underlying PostgreSQL error. Conservative reservation retention is TTL-bounded.

Keep GPS transport failures and counter resets visible in raw results. A trial
with such failures may verify assignments but cannot be silently promoted to an
all-success clean baseline. Runtime fault/restart trials are separate from timing.

## Isolation and prerequisites

Run only on a disposable local Docker daemon with Go 1.25, Python 3 and Docker Compose supporting `!override`. The harness requires `STAGE85B_DISPOSABLE=1` and creates durable synthetic countries, polygons, drivers, rides and events. It does not delete arbitrary SQL or flush Redis. Use a unique Compose project and fresh seed for every trial. Never point the runner at a shared or production database. Ports 25433, 26380, 29093 and 28080–28086 must be free.

From the repository root in PowerShell, generate local secrets once. `.tmp/stage85b.env` is ignored by Git and must not be copied into reports:

```powershell
New-Item -ItemType Directory -Force .tmp | Out-Null
if (Test-Path .tmp/stage85b.env) { throw 'Reuse or explicitly remove the existing disposable environment' }
$password = [guid]::NewGuid().ToString('N')
$jwt = [guid]::NewGuid().ToString('N') + [guid]::NewGuid().ToString('N')
@("POSTGRES_PASSWORD=$password", "DRIVER_WS_JWT_SECRET=$jwt") | Set-Content .tmp/stage85b.env
```

Check configuration, then start the real PostGIS, Redis, Redpanda, migration, topic initialization, two API and two worker roles. The port-only override is [docker-compose.stage85b.yml](../../docker-compose.stage85b.yml).

```powershell
$compose = @('--env-file','.tmp/stage85b.env','-p','rideforge-perf','-f','docker-compose.stage84.yml','-f','docker-compose.stage85b.yml')
docker compose @compose config --quiet
docker compose @compose up -d --build api-1 api-2 worker-1 worker-2
docker compose @compose ps
```

All four app containers must report healthy. Check probes on 28082, 28084, 28085 and 28086. Docker images and environment variables are pinned by the Stage 8.4 Compose file; do not alter pool caps, poll intervals, topic partitions or matching settings during a comparison.

## Fixtures and workloads
Stage 8.5B.2A strengthens the no_supply scenario: success requires a durable MATCHING_FAILED ride and inactive Redis demand membership. It retains the original Stage 8.5B.1 raw files unchanged. Migration 000008 persists five total attempts, a ten-second retry interval and a 120-second overall deadline on each ride; process settings do not reset these values. This is a prelaunch policy. Redis reservation owners are unique acquisition UUIDs persisted on offers. Apply migrations 000007 and 000008 before starting the new binary, drain old processes and clear their disposable reservation keys; use a clean prelaunch database for rollback.

The opt-in Go integration test in [stage85b_benchmark_integration_test.go](../../cmd/api/stage85b_benchmark_integration_test.go) creates two nonoverlapping WGS84 market polygons per seed, one active route per market, deterministic driver UUIDs and region grants. It uses HTTP online and GPS endpoints, authenticated driver WebSockets, open-loop ride arrivals and separate offer ACK and acceptance. GPS continues through setup so early drivers do not go stale. Rides never reuse an accepted driver. The test verifies that each successful ride has an offer row, no unauthorized offer row, a socket receipt, ACK and authoritative acceptance.

Use the wrapper from the repository root; it reads secrets locally without printing them, sets the isolated URLs and writes the raw JSON at the requested path. Use a fresh seed on each run, including after a failed or interrupted run.

```powershell
& scripts/stage85b-run.ps1 -Seed 201 -Drivers 12 -Rides 2 -RideRatePerMinute 2 -Duration '40s' -Warmup '5s' -ResultFile 'docs/audit_reports/stage_8_5b_1_smoke_raw.json'
& scripts/stage85b-run.ps1 -Seed 202 -Drivers 50 -Rides 5 -RideRatePerMinute 5 -Duration '60s' -Warmup '5s' -ResultFile 'docs/audit_reports/stage_8_5b_1_baseline_run1.json'
python scripts/stage85b-analyze.py docs/audit_reports/stage_8_5b_1_baseline_run1.json
```

Use at most one third as many rides as connected drivers, because the matching batch can offer three drivers for one ride. The configured duration must cover the complete open-loop ride schedule. A 50-driver, five-second GPS interval offers ten GPS updates per second. The measured JSON excludes fixture setup counts from GPS rates; it includes the warm-up start, measurement start/end, scheduled and achieved ride counts, schedule slip, per-ride timings, correctness checks and before/after per-role metrics. Histogram bucket quantiles are coarse upper bounds; client timings are exact process-local monotonic durations. Do not infer end-to-end p95 by adding component p95s. Small ride samples do not support a reliable p99.

`-Scenario dense` places authorized supply at pickup, `sparse` spreads authorized supply across nearby cells, `mixed` places unauthorized supply at pickup and eligible supply farther away, and `no_supply` creates live drivers with no region grant. A no_supply trial requires zero offers/assignments, a durable MATCHING_FAILED ride, and inactive Redis demand. `insufficient` grants only the first driver in each market and is verified with one market and two rides: exactly one assignment and one terminal unsuccessful ride. Use a new seed for each scenario and reset isolated volumes between quantitative latency comparisons. Small scenario distributions should not be pooled with dense baseline percentiles.

```powershell
& scripts/stage85b-run.ps1 -Seed 211 -Drivers 12 -Rides 2 -RideRatePerMinute 2 -Duration '40s' -Scenario sparse -ResultFile 'docs/audit_reports/stage_8_5b_1_sparse_raw.json'
& scripts/stage85b-run.ps1 -Seed 212 -Drivers 12 -Rides 2 -RideRatePerMinute 2 -Duration '40s' -Scenario mixed -ResultFile 'docs/audit_reports/stage_8_5b_1_mixed_raw.json'
& scripts/stage85b-run.ps1 -Seed 213 -Drivers 12 -Rides 1 -RideRatePerMinute 2 -Duration '10s' -Scenario no_supply -ResultFile 'docs/audit_reports/stage_8_5b_1_no_supply_raw.json'
```

For Stage 8.5B.2A correctness probes, use a longer terminal observation window and a burst of competing rides:

```powershell
& scripts/stage85b-run.ps1 -Seed 302 -Drivers 12 -Rides 2 -Markets 1 -RideRatePerMinute 120 -Duration '20s' -Warmup '5s' -ResultFile '.tmp/overlap.json'
& scripts/stage85b-run.ps1 -Seed 303 -Drivers 12 -Rides 1 -Markets 1 -Scenario no_supply -Duration '30s' -Warmup '5s' -ResultFile '.tmp/no-supply.json'
& scripts/stage85b-run.ps1 -Seed 304 -Drivers 12 -Rides 2 -Markets 1 -RideRatePerMinute 120 -Scenario insufficient -Duration '30s' -Warmup '5s' -ResultFile '.tmp/insufficient.json'
```

A configured burst rate describes interarrival spacing; report completed assignments divided by the full observation span separately. Worker restarts reset Prometheus counters, so do not subtract before/after counters across a restart. Use durable PostgreSQL outcomes and bounded broker-record attribution for those runs. Do not overwrite the historical Stage 8.5B.1 raw results with new runs.

## Resource and query collection

Take an idle snapshot before seeding, another during the measured window, and one after. Keep resource snapshots separate from the latency trial if the sampling command itself is disruptive.

```powershell
docker stats --no-stream --format '{{json .}}' $(docker compose @compose ps -q api-1 api-2 worker-1 worker-2 postgres redis redpanda)
docker compose @compose exec -T postgres psql -U postgres -d rideforge -c "SELECT state,wait_event_type,count(*) FROM pg_stat_activity GROUP BY state,wait_event_type ORDER BY 1,2;"
docker compose @compose exec -T postgres psql -U postgres -d rideforge -c "SELECT event_type,published,count(*) FROM outbox_events GROUP BY event_type,published ORDER BY 1,2;"
docker compose @compose exec -T redis redis-cli INFO stats
docker compose @compose exec -T redpanda rpk topic describe ride.events
docker compose @compose exec -T redpanda rpk group describe matching-group
```

For a warm-cache query plan, run `EXPLAIN (ANALYZE, BUFFERS)` on a read-only PostGIS covering query with a synthetic point. Never use `EXPLAIN ANALYZE` on a mutating claim or offer query. A low row count and warm cache cannot establish production index behavior. `pg_stat_statements` and Go pprof are not configured by the standard stack; note those gaps rather than exposing a profiling endpoint during this stage. `/metrics` includes Go runtime and PostgreSQL pool gauges. Do not put private coordinates, tokens or DSNs in shared artifacts.

## Interpreting and ending a run

The relay has three publication boundaries before a socket offer. Outbox claim age includes row creation to claim, and separate publication, handler and socket metrics explain the remaining time. A Redis route result is not device receipt. `request_to_accept_ms` times the HTTP 202 command response; `request_to_committed_assignment_ms` times the later PostgreSQL assignment and is available from the corrected 100-driver and subsequent trials. An offer without acceptance still counts as a dispatch offer, while 422, timeout, missing offer, duplicate and schedule slip are separate outcomes. A failed correctness check invalidates that trial as a clean latency baseline; retain its raw file as failure evidence.

Stop new test processes first. The test closes its sockets and GPS goroutines; failed fixtures remain inside the disposable project. After saving results, inspect the exact project name and remove only this project and its volumes:

```powershell
docker compose @compose ps
docker compose @compose down --volumes
```

To compare a future optimization, restore the same image versions, role count, dataset size, ride/GPS cadence, warm-up, duration, market count and test host. Use new unique seeds and a fresh disposable project. Report all failures and generator schedule slips with the latency distribution.

## Stage 8.5B.2B comparison and recovery checks

Stage 8.5B.2C adds `mixed_far` and `rank51` scenarios to the same wrapper. `mixed_far` places authorized drivers about 1.3 km north of pickup, with unauthorized supply at pickup. `rank51` requires 51 drivers and one market for the simplest fixture: the first fifty are unauthorized and colocated, the final authorized driver is farther away. Run rank51 with H3 disabled in the disposable workers to isolate progressive GEO. Restore normal worker configuration afterward. Do not reuse historical raw filenames.

Discovery defaults are `DISCOVERY_MAX_RAW_CANDIDATES=200` (1–2000) and `DISCOVERY_TIMEOUT=2s` (100ms–10s). Raw transfers cap at four times the raw limit; GEO has at most four nearest-prefix rounds. Density and membership reads both charge H3 cell operations, capped globally at150, and generation is capped at ring20. H3 reserves half the raw and between-operation time allowance for fallback. These work limits do not replace the persisted five-attempt/ten-second/120-second matching policy. Profiles still tighten H3 targets and spatial work. Smaller limits can reduce recall; larger limits can increase server work and transaction duration.

Raw scrapes include discovery work and termination counters. `inspected` counts unique examined raw identities including rejected/malformed IDs; `transferred` counts raw returned members including repeated prefixes, not all protocol bytes or validation reply elements. `cells` counts density and membership cell operations; `density_cells` and `density_batches` separate SCARD work. `redis_calls` counts spatial sample/query/validation adapter invocations; density batches are separate. Actual wire round trips, internal Lua commands and script-cache retries are not measured by those counters. GEO COUNT does not bound Redis's internal geographical computation. Report those limits rather than labeling counters as server CPU bounds.

Use a fresh-volume clean dense run for quantitative comparison, with no concurrent compilation/correctness suite. Sparse/mixed/rank51/no-supply/overlap are separate distributions. Preserve any diagnostic run affected by build activity, process resets or fixture cleanup. Deployment-test cleanup must wait for asynchronous offline events to be published and marked processed before deleting driver rows; otherwise the harness itself can produce delayed missing-row DLQ records. Never suppress production errors to hide those records. `stage85b-sample.ps1 -Project rideforge-discovery` reads resource snapshots from the dedicated discovery project (default remains rideforge-latency).

The producer uses BatchSize=1 with synchronous RequireAll. OUTBOX_POLL_INTERVAL defaults to 100ms (valid 50ms–2s); failed relay passes wait two seconds. No listener connection is added. Keep the interval fixed within a comparison. The fifty-row sequential bound, thirty-second fenced lease and ten-second publish context remain unchanged. Setting the interval to 2s reduces idle SQL cost with increased latency; producer rollback requires a migration-000008-compatible binary.

December 6 artifacts use stage_8_5b_2b_: corrected-policy baseline seed 401, instrumented baseline 402, producer-only 403 and final repeats 404–406. Only the latter group is pooled for its fifteen-ride distribution. Original B1 files remain unchanged. See the B2B verification report for failed measurement attempts and measurement limits.

`scripts/stage85b-sample.ps1 -ResultFile <path>` measures relay query call counters and pool waits over a ten-second window, followed by Docker resource snapshots. Use `-WaitForRide` from a second terminal after startup for active work. It targets only rideforge-latency and reads the ignored local environment. The rate includes backlog reads, claim attempts and finalizations; it is not total server SQL volume. Snapshots are not average/peak resource usage. Due-age histograms include precommit, lease and aggregate blocking and cannot establish precise eligible wait.

For actual broker interruption, set STAGE85B_READY_FILE and STAGE85B_RELEASE_FILE to unused absolute .tmp paths, start the harness with a new seed, await the ready file, stop only the disposable redpanda service, then create the release file. Observe pending/attempted SQL rows and worker readiness; always restore the broker in a finally block. Keep the outage within the persisted deadline and observation window. Counter resets invalidate comparative deltas for that process; fault trials must not be pooled with clean timing runs.

For worker recovery run no_supply for thirty seconds, observe a future matching.retry row, SIGKILL only this project's worker services and restart them. Require the same deadline/budget, five attempts, MATCHING_FAILED, no offers and inactive demand. Dedicated relay child-process tests separately kill after claim/before publication and after acknowledgement/before finalization, waiting the actual lease for recovery.

Opt-in `TestStage85BPolicyRuntime` uses an existing no-grant fixture from worker recovery (seed407 by default; STAGE85B_POLICY_SEED selects another fresh workload seed). Set STAGE85B_POLICY_RUN=1, ordinary Stage 8.4 API/database/Redis variables, and optionally absolute STAGE85B_POLICY_RESULT. It creates new HTTP rides, injects an overdue deadline and exercises domain/repository cancellation while real workers run. Cancellation has no HTTP endpoint; the test does not certify immediate cancellation-demand notification. Run fault checks separately from latency measurements. Required-service flags do not authorize interruption of unrelated containers.

## Stage 8.5B.2E consolidated reproduction

The tracked acceptance runners require `-Disposable` and target only the fixed
`rideforge-acceptance` project. They reset that project's volumes between principal
trials. Use a new workspace-relative output directory; never overwrite historical
artifacts or run these commands against real data. Keep the existing private
`.tmp/stage85b.env`, approved runtime settings and image versions. Build the app
image with the existing Compose files before timing, and compile the normal test
executable outside measured windows:

```powershell
docker compose --env-file .tmp/stage85b.env -p rideforge-acceptance -f docker-compose.stage84.yml -f docker-compose.stage85b.yml build
go test -c -tags=integration -ldflags='-linkmode=internal' -o .tmp/stage85b2e.test.exe ./cmd/api
& scripts/stage85b-acceptance-run.ps1 -Disposable -Mode idle -OutputDirectory .tmp/new-acceptance
& scripts/stage85b-acceptance-run.ps1 -Disposable -Mode principal -OutputDirectory .tmp/new-acceptance
& scripts/stage85b-acceptance-run.ps1 -Disposable -Mode background -OutputDirectory .tmp/new-acceptance
python scripts/stage85b-acceptance-analyze.py --index .tmp/new-acceptance/stage_8_5b_2e_run_index.json
```

Principal mode uses three50-driver/10-ride and three100-driver/20-ride trials,
5/10rides-min,10s warm-up,120s window,5s GPS and two markets. Independent supply
is never recycled. Background mode runs330s to span the normal300s H3/demand
cycle. Launch mode is optional and refuses escalation if the predefined host/
generator guards fail; a guard refusal is not an application capacity result.

Run actual correctness probes separately using
`scripts/stage85b-acceptance-check.ps1 -Disposable -Mode <mode> -OutputDirectory .tmp/new-correctness`:
`diversity` (sparse/mixed_far/GEO-only rank51/no_supply), `cross` (stable two-member
group and real pause/resume queued burst), `worker` (kill/restart after durable
retry), `broker` and `redis` (actual container stop/restart). These require the
acceptance topology to be running; GEO overrides and stopped services are restored.
The Ready barrier now follows the prefault metrics scrape; wait for Ready before
pausing/stopping workers. No-supply's harness observation may extend nominal
duration by40s, so report measured_start/end rather than wrapper duration alone.

Measurement version2 uses request-start cohorts, stops scheduling then drains
in-flight five-second-bounded calls, and captures interface setup/accept timings.
The bounded collector reports drops explicitly. ACK write zero durations can be
omitted by Go JSON; the version-aware analyzer includes valid zeros. Assigned
drivers leave ONLINE-only GPS after acceptance HTTP202; achieved GPS falls below
nominal. SQL-observed assignment includes100ms polling; socket ACK write is not
business acceptance. Preserve transport failures separately from success latency.

The stdlib-only `stage85b-resource-sampler.py` runs read-only Docker/metrics/SQL/
Redis/Kafka observations. Raw JSONL has collection timestamps/durations, host and
generator CPU/memory, per-role Go metrics, pool/lock/row counters, Redis INFO and
partition offsets/lag. About5s cadence can miss short spikes; sampled maxima are
not continuous peaks. CPU100%=one core except normalized host CPU; Docker memory
is not process RSS. The analyzer uses only fully contained sample collections and
does not merge incompatible workloads. Counters are client/server operation counts,
not exact Redis network round trips or query CPU. Due-age remains a broader proxy
than eligible outbox wait; component percentiles must not be added.

Stage E results, diagnostics, target qualifications and source/artifact identities
are in [the consolidated report](../audit_reports/stage_8_5b_2e_verification_report.md).
Lifecycle, generator, profiling and resource-budget prerequisites are in
[Stage B.3 readiness](../audit_reports/stage_8_5b_3_readiness_report.md). No sustained
capacity or production sizing is established by these short independent-supply runs.

## Stage 8.5B.3 readiness generator

This prepares bounded lifecycle verification; it is not capacity certification.
The normal non-race executable is compiled before any timed workload:

```powershell
$env:GOCACHE=Join-Path (Get-Location) '.tmp/go-cache'
go test -c -tags=integration -ldflags='-linkmode=internal' -o .tmp/stage853-readiness.test.exe ./cmd/api
& scripts/stage853-readiness-run.ps1 -Disposable -Mode smoke -OutputDirectory .tmp/new-readiness
& scripts/stage853-readiness-run.ps1 -Disposable -Mode small -OutputDirectory .tmp/new-readiness
& scripts/stage853-readiness-run.ps1 -Disposable -Mode moderate -OutputDirectory .tmp/new-readiness
python scripts/stage853-readiness-analyze.py .tmp/new-readiness/stage_8_5b_3_readiness_small_raw.json --resources .tmp/new-readiness/stage_8_5b_3_readiness_small_resources.jsonl --output .tmp/new-readiness/small_summary.json
```

These commands reset only rideforge-readiness volumes and refuse to overwrite raw
paths. Historical readiness executions required2GiB available RAM. The current
controller defaults to the user-approved1GiB capacity reserve; pass
`-MinimumAvailableMemoryBytes 2147483648` to reproduce the earlier guard.
Do not run them concurrently with dependency-backed suites or profile diagnostics.
On this host, guarded workloads remain unverified by the user's explicit choice
after the guard aborted smoke and small runs. Do not treat those partial results
as a completed600s workload. The100/500-driver levels were not attempted.

STAGE853_LIFECYCLE=1 extends the existing harness. Default setup/command workers
are8 each (1-32), GPS request slots16 (1-64); current driver cap1000, full-life
ride cap5000, observation cap600000, pending/registered offers bounded by planned ride count.
Drivers are sorted for reproducible seeded GPS phase assignment. A timer per
bounded driver maintains its cadence and increasing sequence; STAGE853_GPS_BURST=1
is an explicit alternate shape. Missed schedules, queue pressure and dropped
observations are reported, never silently relabeled as lower offered throughput.

STAGE853_ACCEPT_DELAY=100ms, PICKUP_TIME=1s, TRIP_TIME=6s and POST_TIME=1ms are
accelerated simulation defaults (full variable names have the STAGE853_ prefix).
They are not realistic occupancy or product policy. Timings permit0-10m and must
fit the bounded85m test lifetime including setup/drain. Kind accelerated/mixed uses
those declared settings; realistic requires explicit pickup/trip timing; exhaustion
allows deliberate oversubscription and records authoritative matching-failed
outcomes; gps_only requires zero rides. Dispatch-only keeps STAGE853_LIFECYCLE off.

Feasibility checks use rate times (accept/pickup/trip/post/fresh-GPS recovery duration),
with a20% available-supply reserve unless exhaustion is explicit. A500-driver
population cannot sustain50rides/min with20-minute occupancy (about1000 occupied
at100% acceptance). Current generator bounds do not authorize that future workload.
Synthetic WS credentials last90m in full-life mode to cover its bounded test
lifetime; command tokens are generated at each command. No production issuer is
implemented or authentication bypass used.

Separate available/BUSY GPS cohorts, command durations, assignment observation,
completion-to-eligibility, driver stages/reuse, setup/drain, generator work and
resource samples are retained. Slow per-ride observation cannot serialize unrelated
commands. Early socket offers remain bounded until their actual creation-response
ride ID registers. Latency excludes configured simulation waits. SQL observation
and eligibility polling have nominal100ms granularity plus scheduling/I/O.

STAGE853_STOP_FILE stops new schedules, drains bounded in-flight operations,
saves partial/censored results and exits nonzero; the guard controller has a
bounded fallback for an unresponsive generator. A resource-interrupted run is
never a pass. Request-start cohorts retain draining responses and bounded failure
categories, without tokens/payloads. The first guarded diagnostic used the older
force-stop path and consequently lacks its final client latency JSON; do not
invent missing measurements from server counters.

After a completed smoke fixture, `stage853-lifecycle-check.ps1 -Disposable -Fault
redis|broker|restart` uses actual container interruption and committed-state
readback. It continues the seed4201 driver's history through authenticated commands;
no manual BUSY-to-ONLINE or ride-state reset is used. `TestStage853LifecycleProbe`
also accepts STAGE853_PROBE_DRIVER for an existing completed synthetic fixture.
Set STAGE853_PROBE=1 and STAGE85B_DISPOSABLE=1 plus the ordinary Stage84 URLs,
private DSN/Redis/JWT environment. Deployed TestStage85TwoMarkets with
STAGE853_COMPLETE_GEOGRAPHY=1 proves overlapping STARTED trips and concurrent
completion across markets; STAGE853_CONCURRENT_RESULT writes its JSON evidence.

See [the lifecycle contract](ride_lifecycle.md), [separate profiling](stage_8_5b_profiling.md)
and the readiness verification/report for tested scope and remaining host gates.

Final readiness feasibility uses authorized supply separately for each market.
POST_TIME suppresses ONLINE GPS until its pause ends; BUSY tracking continues.
Intentional suppressions are counted separately from missed schedules. Completed
counts come from authoritative terminal readback. Eligibility observations that
lose the race to a new assignment are censored, never included as zero-latency
samples. The final generator configuration still requires sustained validation
on a suitable host; this host's guarded workloads remain unverified by user choice.

Latest readiness update: a subsequent guarded retry passed both50/100-driver600s runs. Earlier unverified-host notes describe prior attempts. See the current readiness report and memory_recheck3 evidence. Those historical executions retained the 2 GiB guard.

## Stage 8.5B.3 capacity campaign

The user approved a configurable 1 GiB available-host-RAM reserve for this campaign.
`-MinimumAvailableMemoryBytes` defaults to 1073741824 and rejects lower values.
It measures RAM, independently of the 5 GiB free-disk guard. OOM, sustained sampled
Docker VM swap pressure, sampler failure and guard errors stop new generation and
drain bounded work. Inspect both execution JSON and raw results; a stopped workload
is never a pass. Native Windows paging rates and kernel PSI are not available in
this sampler. Do not interpret missing visibility as zero paging.

Compile the ordinary integration test executable before timed work. Never run
compilation, coverage or races alongside principal measurements:

```powershell
go test -c -tags=integration -ldflags='-linkmode=internal' -o .tmp/capacity.test.exe ./cmd/api
& scripts/stage853-readiness-run.ps1 -Disposable -Mode capacity -DriverCount 500 -RideCount 1500 -RideRatePerMinute 50 -MeasurementSeconds 1800 -CommandWorkers 16 -GPSWorkers 64 -TestBinary .tmp/capacity.test.exe -OutputDirectory .tmp/new-capacity-500
& scripts/stage853-readiness-run.ps1 -Disposable -Mode capacity -DriverCount 1000 -RideCount 3000 -RideRatePerMinute 100 -MeasurementSeconds 1800 -CommandWorkers 32 -GPSWorkers 64 -GPSSlotWait 1s -TestBinary .tmp/capacity.test.exe -OutputDirectory .tmp/new-capacity-1000
python scripts/stage853-readiness-analyze.py .tmp/new-capacity-1000/stage_8_5b_3_readiness_capacity_raw.json --resources .tmp/new-capacity-1000/stage_8_5b_3_readiness_capacity_resources.jsonl --output .tmp/new-capacity-1000/summary.json
python scripts/stage853-analysis-test.py
```

Capacity mode permits 1,000 drivers, 5,000 rides, 60 measured minutes and 600,000
observations within an 85-minute lifetime. Synthetic socket credentials last 90
minutes. These limits supersede the earlier readiness generator ceilings above;
they do not certify every possible combination. Realistic mode requires explicit
pickup/trip timings and checks per-market supply feasibility. Normal drain waits
for bounded trips; interrupted drain remains short. Completion in drain belongs
to its arrival cohort, not to the measured-interval completion rate.

`-Balanced` spreads GPS/creation across declared APIs and sends lifecycle commands
to another API. `-Distributed -Moving` enables a bounded synthetic grid and motion;
these flags alter the fixture and prevent pooling with the static dense reference.
`-Kind gps_only -RideCount 0`, sparse/mixed_far scenarios and exhaustion fixtures
must remain separate diagnostics. The optional one-second GPS-slot wait never
extends beyond the next cadence deadline. Retain wait counts, unsent schedules,
queue pressure, HTTP errors and draining observations; do not lower offered load
to disguise a generator failure.

`-APICount 4 -WorkerCount 2` or the inverse loads `docker-compose.capacity.yml`,
reusing reference application images. Two topic partitions still permit only two
assigned serial consumers. Extra workers add outbox/reconciliation/connection cost.
The observer pool is capped at eight; eight application replicas at ten connections
plus observer/admin capacity must stay below PostgreSQL's configured ceiling.
Do not change partitions or application pool sizes to manufacture a scaling pass.

Before resetting a fixture, save authoritative readback using
`scripts/stage853-capacity-invariants.sql`, demand registries, consumer group and
DLQ offsets. The SQL is read-only diagnostic tooling, not a repository query.
Historical artifacts remain immutable. The capacity verification report records
the exact local operating envelope, generator failures and unverified larger levels.

The controller now rejects resource samples older than30seconds while accepting
the last complete fresh line during a partial JSON write. Executions record the
test binary SHA256 and sample-age limit. Direct request-to-assignment observation
is an additive per-ride field; older raw files are reported as missing that total,
never reconstructed by adding percentiles. Analysis invalidates counters and
histograms across process restart/missing samples, even if new counters exceed
their old values. Run both accounting and guard fixtures after changing tooling:

```powershell
python scripts/stage853-analysis-test.py
powershell -NoProfile -File scripts/stage853-guard-test.ps1
```

For Linux dependency-backed races on Docker Desktop, the existing availability
safety test requires `REDIS_TEST_ADDR=host.docker.internal:26380` (and the same
published address for `RIDEFORGE_TEST_REDIS_ADDR`), not the Compose service alias.
Keep the guard intact. PostgreSQL/Kafka may use their isolated Compose network
addresses. Supply secrets through a private temporary env file, remove it after
the run, quiesce application roles before integration fixtures and never bake
the env file into the source-only test image.

The [capacity report](../audit_reports/stage_8_5b_3_verification_report.md) records
the clean30minute results, failed generators, all four replica screens, representative
recovery, exact checks/skips and remaining unverified levels. The gzip evidence
manifest retains source/stored hashes. The cost report distinguishes public price
inputs from capacity and deployment assumptions. These results authorize no
production launch, cloud purchase or unbounded larger workload.

### Stage 8.5C failure and endurance verification

Keep Stage C output in new directories and retain B.1/B.2/B.3 data unchanged.
The principal endurance configuration is 500 drivers, 3,000 rides, 50 rides/min,
5-second GPS, 3,600 measured seconds, two APIs/two workers, 16 command workers
and 64 GPS workers with the existing one-second slot wait. Use the current
compiled test executable and the unchanged guarded readiness runner. Do not
compile, run coverage or race tests alongside principal timed measurements.
The 600,000-observation and 85-minute lifetime bounds still apply. Approximately
360,000 GPS plus 15,000 lifecycle observations and setup/drain fit that cap.

`stage85c-growth-sampler.py` adds read-only once-per-minute relation/index/database
sizes, row counts, WAL byte counters and broker disk usage for the explicitly
owned readiness project. It is independent of the existing five-second safety
sampler, which remains authoritative for resource stop decisions. WAL counters
are emitted bytes, not retained WAL disk size. Broker allocation can grow in
segment-sized steps. Report errors and actual observation windows.

`stage85c-fault-campaign.py --fault <scenario> --disposable` runs isolated bounded
diagnostics with fresh fixtures and the existing guarded workload controller.
It records actual injected/restored boundaries, readiness and PostgreSQL timeline
snapshots. An injected-outage workload failure is diagnostic evidence, not a
healthy-load pass. Broker group/offset/lag samples remain in resource JSONL.
Logical restore, actual API cohorts and phased component restarts have separate
evidence classes. Follow the [failure runbook](stage_8_failure_recovery.md) and
the Stage C verification report; do not infer failure RTO from readiness alone.
