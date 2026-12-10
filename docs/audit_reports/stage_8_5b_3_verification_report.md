# Stage 8.5B.3 capacity verification

Date: 2026-12-08, Asia/Calcutta. **COMPLETE - LOCALLY VERIFIED for the explicitly
bounded synthetic capacity assessment below.** Historical readiness/B.1/B.2 results are preserved and are not
counted as new capacity-stage passes.

## Scope and reference

The source-before manifest records the dirty worktree separately from HEAD
`4e2e0e857086454917d6964bc659fd4a8fd4a199`. Changes in this campaign concern benchmark
test code, scripts, analysis, replica fixtures and documentation. No production
runtime optimization, migration, repository SQL, application pool, producer,
partition or discovery change was made.

Reference: two APIs/two workers; pool10open/5idle per application; two Kafka
partitions/serial handlers; synchronous BatchSize1/RequireAll;100ms relay;
ownerless H3res8; discovery raw200/transfer800/cells150/GEOround4/timeout2s;
reservation20s; persisted five-attempt/10s/120s matching policy. Geographic
discovery, PostGIS containment, serviceability, driver grants and authoritative
PostgreSQL offers/assignments remain separate responsibilities.

Accelerated fixture: accept100ms/pickup1s/trip6s/post1ms, staggered5sGPS and two
synthetic markets. Static dense drivers share market pickup coordinates. Reference
GPS/creation uses API1, lifecycle API2; sockets are split. Balanced alternatives
explicitly rotate ingress and use cross-node commands. Moving/distributed and
realistic-trip alternatives are distinct fixtures, not pooled reference samples.
Reuse always follows committed completion and fresh eligible GPS; no BUSY reset.

Shared Windows 11 Pro build26200 host: Intel i7-1165G7,4cores/8logical CPUs,
about20GiB visible RAM; Docker Desktop28.4.0 exposes8vCPU/10299133952bytes.
Host and Linux test image use Go1.25.3. Actual root schema version is8, clean.
Other projects
were left untouched. This is not dedicated production hardware. Principal timed
measurements never share compilation, coverage or races. Profiles are separate.

## Capacity results

Duration excludes setup/drain. Completion counts include that arrival cohort
finishing in drain; calendar completion throughput is reported separately.

| Drivers | APIs | Workers | Duration | Actual GPS/sec | Offered rides/min | Completed rides | Offer p95 | Result |
| --- | --- | --- | --- | --- | --- | --- | --- | --- |
|100|2|2|120s|20.00|10|20/20|342.200ms|Reference pass|
|250|2|2|300s|49.993|25|125/125|325.166ms|Screen pass|
|500|2|2|300s|99.973|50|250/250|398.285ms|FAIL:8GPS slot misses,16slots|
|500|2|2|300s|About100|50|250/250|391.251ms|Screen pass,32GPS slots|
|500|2|2|1800s|About100|50 planned|1454/1500 planned|374.622ms|FAIL:46unsent rides,9GPS misses|
|500|2|2|1800s|99.997|50|1500/1500|339.782ms|Sustained pass,16command/64GPS workers|
|1000|2|2|300s|199.983|100|500/500|344.327ms|Screen pass|
|1000|2|2|1800s|199.961|100|3000/3000|351.718ms|FAIL:62GPS slot misses|
|1000|2|2|300s|About200|100|500/500|331.940ms|Screen pass, optional1s slot wait|
|1000|2|2|1800s|199.988|100|3000/3000|335.041ms|Sustained pass,32command/64GPS workers, optional wait|
|500|2|2|120s|100.00|0|0/0|N/A|Distributed moving GPS-only pass|
|500|2|2|180s +350.173s drain|100.00|4|12/12|324.576ms|Distributed moving realistic-trip diagnostic pass|

Clean500sustained:179994/179994successful measured GPS calls; zero ride/GPS misses,
drops, pool waits, consumer retry/DLQ increments. Queue stayed0; outstanding tasks
peaked11. Minimum available RAM2596921344bytes; lag peaked5/drained0.

Clean1000sustained:359979successful GPS calls (355764available/4215BUSY). All3000
rides completed;99.492completions/min including drain versus100/min arrival-cohort
rate. Zero ride/GPS misses, drops, pool waits, consumer retry/DLQ increments.
GPS schedule-slip p95 available1.066ms/BUSY1.694ms, max197.560ms. Minimum available
RAM2536751104bytes (2.36GiB). Optional slot waiting recorded **zero actual waits**
in both clean1000repeats; waiting is not proven to cause their improvement over
the earlier failed trial. Helper tests/Linux races cover waiting safety.

Realistic diagnostic explicitly used1min pickup/5min trip. All12completed with
zero scheduling misses;1.358completions/min including drain. It proves longer
BUSY tracking, not sustained realistic4rides/min or a production trip distribution.
Additional categories (500 drivers, balanced ingress,120s windows):

| Scenario | Requested | Completed | Terminal unsuccessful | Offer p95 | Result |
| --- | --- | --- | --- | --- | --- |
|Sparse supply|30|30|0|324.701ms|Pass|
|Mixed authorization with farther eligible supply|30|30|0|334.672ms|Pass|
|Burst, one authorized driver per market|10 at500/min burst|6|4|40527.650ms among6offered|Pass for deliberate exhaustion; fails clean-supply latency target by design|
|No authorized supply|2|0|2|N/A|Pass:zero offers, both MATCHING_FAILED|

The burst had zero generation misses, infrastructure retries or DLQ increments;
all four unsuccessful rides reached MATCHING_FAILED, both demand registries were
zero and no pending outbox remained. Its long offer delays represent bounded
business redispatch under exhausted supply and must not be pooled with clean runs.
The no-authorization fixture also ended with both demand registries0, no pending
outbox, no unauthorized offers and DLQ offsets0/0. Its clean business outcomes
produced no consumer retry/DLQ increment. The deployed policy regression passed
deadline-before-future-retry and cancellation checks without advancing attempt1.

## Resource utilization

CPU is mean sampled percent of one core; memory is maximum sampled Docker MiB,
not process RSS or an allocation recommendation. About5s samples miss short peaks.
Sampler overhead and co-resident host work are included.

Host normalized CPU mean/max was43.83%/89.37% at500drivers and51.47%/96.43%
at1000drivers. Generator mean/max consumed4.85%/8.75% and9.87%/18.68% of one core
respectively. Shared-host spikes are not attributable to the app alone and reduce
confidence in extrapolating headroom to larger populations.

| Workload | API CPU/memory | Worker CPU/memory | PostgreSQL CPU/memory | Redis CPU/memory | Kafka CPU/memory | Host headroom |
| --- | --- | --- | --- | --- | --- | --- |
|500clean30min|9.41%/51.96;2.97%/49.19|4.68%/20.84;5.09%/27.02|10.12%/109.70|5.08%/13.13|2.78%/340.00|Min2.42GiB available RAM|
|1000clean30min|17.35%/84.14;4.86%/76.08|8.33%/27.41;8.75%/28.25|17.50%/142.20|9.61%/18.52|4.54%/358.20|Min2.36GiB available RAM|

1000clean30min:creationp9538.027ms; availableGPSp959.340ms; acceptancep9523.523ms;
completionp9531.263ms; acceptance-to-assignment-observationp95193.530ms (polling
included). Request-to-committed-assignment and histogram bounds must be measured
directly, never estimated by adding percentiles. Sustained offerp99 was412.995ms
at500drivers (1500observations) and398.678ms at1000 (3000observations). Matching
histogramp95 was at most100ms in both; this is a bucket upper bound, not exact
execution latency. Earlier sustained raw files lack a directly correlated total
request-to-assignment value. After adding that test-only observation, a separate
500-driver/50-ride/60s clean run passed50/50 with totalp95663.546ms/max1958.580ms,
zero missing observations and no generation misses/retry/DLQ increments. It includes
the configured100ms acceptance delay. Its offerp95353.531ms/p991165.798ms is a small
separate sample, not a replacement for the sustained measurements.

Redis:about6612server commands/sec, not wire RTTs; used memory4.04MB to8.71MB,
sampled keys5052to19976 as versioned ride/demand records accumulated. No eviction
or rejected-connection increment. Four extra server error replies were unclassified
by INFO, with no corresponding client GPS failures; this is not zero Redis errors.
PG:no sampled blocked sessions or pool waits; longest sampled transaction age
48.818ms and maximum24sampled connections in the1000-driver trial. I/O timing was
disabled:zero timing counters do not prove zero disk cost. First/last tenths of
that trial had API1 heap medians38.09/38.82MB and API2 35.19/39.01MB; goroutine
medians1033/1032 and1032/1032. RSS grew92.29/99.34MB and82.15/96.74MB. This is not
proof of leak freedom beyond30minutes. Docker VM counters recorded220swap-in pages,
zero swap-out pages,151major faults and zero OOM increments; no container OOM was
observed. Native Windows paging-rate visibility is absent.

Two storage readbacks1345.877s apart during the earlier generator-failed500-driver
run recorded52760165additional WAL bytes (39201B/sec),6578176B outbox relation
growth and2228224B processed-event growth. This is valid interval diagnostic data,
not a clean capacity pass, marginal bytes per ride or production retention forecast.

## Horizontal scalability

Equivalent balanced-ingress screens:1000drivers/500rides/300s each. They compare
equal offered load; they do not measure maximum sustainable throughput.

| Configuration | Sustainable throughput | Offer p95 | Resource cost | Scaling efficiency | Limitation |
| --- | --- | --- | --- | --- | --- |
|2APIs/2workers|100/min offered;500completed screen|339.838ms|72.553relay SQL attempts/sec|Equal-load reference; ceiling unknown|Not a new sustained test|
|4APIs/2workers|Same offered load;500completed screen|335.344ms|72.343relay attempts/sec;2extra APIs|No saturated-throughput efficiency established|250sockets/API observed; actual distributed ingress|
|2APIs/4workers|Same offered load;500completed screen|326.976ms|110.781relay attempts/sec|No extra assigned consumers|4members,2assigned partitions|
|4APIs/4workers|Same offered load;500completed screen|327.075ms|110.548relay attempts/sec;8app processes|No saturated-throughput efficiency established|Two-partition ceiling remains;min1.28GiB available RAM|

Live group/counter evidence showed matching on workers2/4, workers1/3 unassigned.
Additional workers still run relays/reconciliation. No partition/parallel-consumer
or geographic-ownership change. Idle4worker65s observation:78.227relay client SQL
attempts/sec,2347/2347empty claims. Settled2worker65s comparison measured38.982
attempts/sec,1170/1170empty claims. Both had zero successful claims and no sampler
errors. Extra replicas roughly doubled idle relay query attempts in these samples.
Eight app replicas can reserve80PG connections; observer is capped8, leaving
administration/monitoring below the configured100. This is not app pool tuning.

## Bottleneck analysis and trade-offs

| Component | Observed issue | Supporting evidence | Recommended action |
| --- | --- | --- | --- |
|Generator GPS|Slot misses|Strict failed screens/sustained trials; cited failures had no overdue misses|Use recorded bounded settings, retain miss/slip accounting|
|Generator commands|8workers could not sustain50arrivals/min|Outstanding8, queuep95/max16,46unsent rides|16worker repeat passed; do not tune app pools from this symptom|
|Kafka topology|4members still2assigned consumers|Actual group/partition and matching readbacks|Keep2workers absent demonstrated need; no partition change|
|Relay|Continuous idle SQL cost multiplied by workers|4worker idle78.227attempts/sec; loaded comparisons above|Monitor cost; no outbox latency optimization here|
|PG retained data|Rows/indexes grow with rides|3000ride final:outbox19988480B,processed6766592B,offers2187264B,rides1302528B|Define retention/archive/recovery before long-lived production; no speculative index or deletion|
|Redis projections|Memory/key count grew through30min|INFO first/last and TTL registry observations|Budget retained records; short runs do not prove indefinite bounded memory|
|Application|No saturation identified|Low average CPU, no sustained pool/backlog growth; small loaded profiles|No production optimization justified|
|Host|Shared RAM/CPU variability limits extrapolation|Guarded partial runs and sampled headroom|Keep guards; use representative dedicated hardware for larger levels|

First measurable limits were generator admission/command execution, not an app
ceiling. Loaded15s profiles yielded640ms API/440ms worker CPU samples, dominated
by runtime/syscall/futex. Heap/allocations/goroutine/mutex/block bytes remain private.
The parent diagnostic stopped on a guard error; a separate profiled60s validation
passed. Query-category totals include setup, not isolated steady-state SQL CPU.
No change to matching transactions/discovery/polling/durability is justified.

## Correctness, guards and final verification

Final SQL after1000clean30min:3000COMPLETED; zero conflicting active drivers,
BUSY-without-assignment, over-budget rides, unauthorized offers, invalid configured
routes, offers past deadline, stale active offers, missing reservation owners or
pending outbox.44000processed markers; both demand registries0, consumer lag0,
DLQ offsets0/0. Configured grants/routes were static; this is not historical
authorization reconstruction. A separate live STARTED-ride oracle verified BUSY
GPS excluded available GEO/H3 membership.

User-approved available-host-RAM reserve defaults1GiB (1073741824bytes), rejects
lower values and is recorded per execution; historical2GiB artifacts are unchanged.
Disk below5GiB, observed OOM, sampled sustained Docker swap, sampler failures or
guard errors stop/drain work. Kernel PSI/native Windows paging rates are unavailable;
missing data is not zero paging. The swap guard is a coarse per-poll heuristic,
not a precise normalized paging-rate meter. Early invalid diagnostics (sampler
duration ceiling; cast/partial JSON read) are preserved. Partial final lines are
now tolerated and sampler completion is required. Failed trials are not passes.

Final review reproduced a stale-sample bug in the read helper (RED), then added
a30second maximum sample age. The guard fixture now passes fresh/partial-tail,
stale, malformed timestamp and invalid-shape cases (GREEN). Later executions
record this age bound and test executable SHA256. Earlier sustained raw telemetry
is retained with its actual earlier controller semantics; it is not relabeled.
Early executions lacked per-run executable hashes; retained binaries/source
manifests provide partial provenance, not an invented exact association.

### Representative recovery

A separate500-driver/90-ride/180second balanced load performed an actual SIGKILL
of worker1, followed by a broker stop/start with five seconds of stopped dwell.
Worker readiness returned in4.358s; broker/worker readiness in10.242s including
the outage. These are readiness timings, not full dispatch recovery times.
All90rides eventually completed; offerp9551.726s/max64.370s, with zero missed
ride/GPS schedules. Combined interruptions/rebalance are not isolated causal
benchmarks. While the broker was stopped, SQL recorded14REQUESTED/9COMPLETED,
three pending outbox rows and no assignment conflict. Immediately after readiness,
one pending row remained. Final SQL recorded90COMPLETED, no invariant violation,
no pending outbox, no active demand and DLQ offsets0/0. Valid lag samples peaked2;
the outage sampling gap prevents a continuous peak-lag claim.

Per-process counters reset on worker restart. Review reproduced the case where
new process counters exceed old boundary values (RED) and now invalidates those
intervals using process start identity, including pooled histograms/relay totals
(GREEN). Recovery retry/pool/relay aggregate deltas are therefore null, not zero.
Raw identities, service errors, state readbacks and final offsets remain evidence.

After load, three actual container-interruption probes passed: Redis, broker, and
API1 plus both workers. Each continued the same synthetic driver's history through
authenticated interfaces, terminal completion and fresh-session reuse. They verified
BUSY GPS exclusion, stale-session rejection, replay/old-command safety and exactly
one completion event. The broker probe observed COMPLETED plus one unpublished
outbox row during outage, then recovery. Redis recovery explicitly restarted workers
to exercise startup reconciliation. These are targeted single-driver probes, not
fleet-wide reconnect storms. Stage8.4 cross-node offer flow and Stage8.5A two-market
concurrent completion also passed separately against actual processes.

### Current-source verification gates

| Gate | Actual command/scope | Result |
| --- | --- | --- |
|Native full suite + coverage|`go test -cover -ldflags='-linkmode=internal' -tags=integration -p 1 -count=1 -json ./...` with all three required-service flags|374test/subtest passes,0failures,9explicit skips;50package coverage records|
|Vet|`go vet ./...` and `go vet -tags=integration ./...`|Both exit0|
|Full Linux required-service races|Source-only Go1.25.3 image; `go test -tags=integration -json -race -p 1 -count=1 ./...`|Corrected full run:374passes,0failures,9skips;exit0|
|Initial Linux attempt|Same source/image; Redis service alias supplied to a loopback-only safety test|FAILED:373passes/1failure/9skips; preserved; no race report or code change|
|Actual deployed regressions|Precompiled executable runs `TestStage84RealAPIWorkerOfferFlow` and `TestStage85TwoMarkets`, with required deployment flag and concurrent completion enabled|2passes; separate from bulk-suite skips|
|Actual policy/recovery|Policy runtime test;3container-interruption lifecycle probes;500driver loaded worker/broker fault diagnostic|All passed within the stated scopes|
|Generator/measurement checks|Focused `TestCapacity|TestLifecycle`;5Python accounting cases;PowerShell fresh/partial/stale/invalid telemetry fixtures|Passed; relevant RED/GREEN evidence retained|
|Script/Compose|PowerShell parser;5Python syntax checks;reference/capacity/profiling `docker compose config --quiet`|Passed|
|Formatting/whitespace|`gofmt -l cmd internal`, capacity-source comparison,`git diff --check`|Campaign Go changes formatted;diff check passed;30pre-existing unchanged files still have formatting drift|

The first Linux run failed because `TestDriverLocationService_H3IndexTracksAvailability`
correctly rejected `redis:6379`. The full rerun used its approved Docker Desktop
host alias `host.docker.internal:26380`; the safety guard was preserved. Both
attempts remain in the archive. Native required-service addresses were the
published loopback endpoints. PostgreSQL test schema was cloned, schema-only,
from the actual version8 migrated disposable database into a fresh `latency_tests`
database. Application roles were paused so reconciliation could not race test
fixtures. No source secret or environment file entered the Linux image/archive.

Coverage includes0%cmd/api entrypoint coverage and is not an80%whole-repository
claim. The bulk-suite skips were exactly:Stage84real offer flow, Stage853lifecycle
probe, Stage85two markets, Stage85Bbaseline, Stage85Bpolicy runtime, relay process
helper, Stage83Cphased Redis restart, Stage83Cworker child and actual-Redis-restart
location test. Opt-in runtime/benchmark cases were exercised separately above;
subprocess parent tests exercised their child protocol. The remaining separately
gated phased-restart variants were not executed and are not counted as passes.
Windows native race linking remains outside this run; Linux supplied the race gate.
Remote CI is unrun. No schema, production SQL or workflow change in this campaign:
new migration/sqlc/workflow checks are not applicable to its changes.

### Changes, provenance and deployment

Changed existing source is limited to the benchmark generator/workload tests,
runner/sampler/analyzers and their documentation. Added files include
`cmd/api/stage853_capacity_fixture_integration_test.go`,
`docker-compose.capacity.yml`,the accounting/guard fixtures and read-only
`scripts/stage853-capacity-invariants.sql`. No production function was removed.
Comparison with889starting file hashes found no missing file, no production
runtime/migration change and220unchanged historical B.1/B.2/readiness artifacts.
The30formatting-drift files also exactly match their starting hashes.

Raw cases, execution metadata, resources, readbacks, checks and binary identities
are indexed in [the evidence manifest](stage_8_5b_3_capacity_evidence/manifest.json).
Large JSON/JSONL files are losslessly gzip-compressed; source and stored SHA256
hashes are both recorded. Private profile bytes remain ignored locally; hashes
and diagnostic limitations are exported. Early per-run executable provenance is
incomplete as disclosed above; no historical artifact is overwritten.

There is no production rollout or database migration for these benchmark changes.
Use explicit disposable ownership and fresh output paths. Replica experiments
reuse reference images; rollback is to omit the capacity override and recreate
only the owned test topology. Do not change durable production rows, offsets,
partitions, policy values, pool sizes or caches to reproduce this report.
Cleanup removes only the owned test stack/network/data volumes and dedicated race
cache; retained images/private raw files remain available for review.

## Infrastructure sizing and provisional verdict

The [cost report](stage_8_5b_3_infrastructure_cost_report.md) separates public price
inputs from unverified cloud models.1000local synthetic drivers do not certify a
provider VM, realistic rider demand or replicated broker capacity.

Highest attempted/completed population:1000. Highest clean sustained fixture:
1000drivers/about200GPS/sec/100arrival-cohort lifecycle completions/min over30min.
Application saturation/maximum capacity unknown. No60min endurance or2500+driver
result claimed. Conservative **local accelerated-workload planning envelope**:
500connected/100GPS-sec/at most50arrivals-min, below the highest tested load. This
is not a production launch limit. Realistic capacity depends on pickup/trip/recovery,
acceptance, geography and failure reserve;500drivers at20min occupancy already
require a much lower arrival rate before pickup/recovery overhead.

The host did not force-stop the clean1000-driver sustained run. Progression ended
at the bounded generator's1000-driver limit amid shared-host CPU/RAM variability;
no2500-driver preflight or measured hardware ceiling is implied. The60minute
endurance,2500/5000/10000-driver levels, realistic sustained peak, fleet reconnect
storm, cloud/HA capacity and reliable-launch sizing remain **UNVERIFIED / NOT
ATTEMPTED**. Four configurations were verified at equal offered load, not at their
maximum throughput; a numerical horizontal scaling-efficiency factor is unknown.

**Final verdict:** close Stage8.5B.3 only for this bounded local assessment. Highest
attempted/completed/clean sustained population is1000; maximum achieved measured
GPS rate is200/sec in screens,199.988/sec in the clean30minute1000-driver run;
maximum clean arrival-cohort full-lifecycle throughput is100/min (99.492/min
including drain). First proven limits were the generator. App saturation was not
observed. The conservative500-driver accelerated planning envelope is not a public
launch capacity guarantee. Prices are verified public inputs; infrastructure costs
and cloud capacity are modeled/unverified. Stage8.5C may be separately scoped for
the tested local envelope; it has not begun and this task authorizes neither its
execution, a purchase nor production market activation.
