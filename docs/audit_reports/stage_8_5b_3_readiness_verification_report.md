# Stage 8.5B.3 readiness implementation and verification

**Latest result: both600s guarded50/100-driver readiness runs passed; see Current closure below. Earlier OPEN verdicts record the prior memory-limited attempts.**

Date: 2026-12-07. This is lifecycle/generator/profiling preparation, not Stage B.3
capacity certification. Artifact timestamps are UTC unless otherwise stated.

## Verdict

**The implementation is delivered; core lifecycle correctness is locally verified.
Full sustained-readiness acceptance remains OPEN.** The host-memory guard stopped
the smoke and50-driver workloads. The user explicitly chose to keep guarded
workloads unverified on this host. The planned600-second50/100-driver acceptance
gate is therefore not passed;100/500-driver readiness workloads were not attempted.
No production-capacity, all-target readiness or production-readiness claim follows.

Authoritative arrival/start/completion, assignment ownership, duplicate/concurrent
commands, safe reuse and BUSY tracking were exercised through actual APIs/workers
and real dependencies. One driver completed three successive rides, then six total
through targeted recovery probes. A separate guarded50-driver diagnostic reached
14 COMPLETED rides: two drivers completed seven each. A final targeted probe
completed an eighth ride for one of them. Two separate synthetic markets reached
STARTED together and completed with concurrent cross-API commands. These are
distinct fixture histories, not one pooled workload.

The generator now implements the requested bounded setup, independent GPS,
lifecycle execution, early-offer correlation, feasibility and accounting. Its
final configuration requires sustained validation on a suitable host. Profiling
is prepared and privately verified. **Stage B.3 must not begin on this host under
the current guard; a provisioned test environment and passing readiness runs remain
prerequisites.** No B.3 capacity workload or paid provisioning was performed.

## Audit, preservation and scope

Initial branch staging, HEAD4e2e0e857086454917d6964bc659fd4a8fd4a199, with extensive
pre-existing uncommitted B.1–B.2E work. The799-file before manifest distinguishes
this task from the earlier changes; HEAD alone does not identify the implementation.
Historical B1/B2A–E reports/raw artifacts remain unchanged. The prior B.2E-era
readiness assessment is archived before updating its requested current path.

Confirmed gaps: the domain already had ARRIVED/STARTED/COMPLETED but no application
commands; driver-only CompleteRide could restore availability without completing
a ride; driver GetByIDTx did not lock; GoOnline could overwrite active BUSY status;
GPS accepted only ONLINE; setup/acceptance were serialized, GPS burst together,
early offers could be discarded, and profiling was absent. The implementation
plan preceded changes and principal settings. No new ride states, schema, payment,
OTP, proximity, legal policy engine or scheduler was introduced.

PostgreSQL remains authoritative. H3/Redis discovery, PostGIS containment, route
serviceability, driver grants and transactional offer/assignment decisions remain
separate. Ownerless cells and geographically generic matching are unchanged.
MatchingEngine, producer, relay algorithm, discovery budgets, partition count and
production pool/recovery settings were not optimized or redesigned in this task.

## Lifecycle, authentication and transaction contract

POST /driver/rides/arrive, /start and /complete (all under /driver/rides/) use a
strict single JSON object with ride_id and optional matching driver_id, bounded
to4KiB. Signed HS256 credentials require unexpired exp, authenticated driver sub
and **rideforge-driver-lifecycle** audience. The existing WS/location audience
rideforge-driver-ws is not broadened. Accept/reject also require command scope.
Test signers are synthetic helpers; production issuance remains separate.

RideService.AdvanceRide uses repository ports: lock ride, validate owner/domain
order, lock driver for completion, version-save state and insert outbox work in
one PostgreSQL transaction. Arrival/start preserve the active assignment. Completion
transitions STARTED→COMPLETED, releases the existing partial-unique active-state
condition and changes BUSY→ONLINE intent with a persisted status revision/event.
OFFLINE remains OFFLINE. Availability commands lock only the driver and never
subsequently lock a ride; GoOnline rejects any active accepted/arrived/started ride.
No Redis/Kafka call is needed to commit completion.

Exact-state duplicates return200 without new versions/events. An old completed
ride never updates its driver, even after a subsequent assignment. Older arrival/
start commands reject after later state. Wrong identity/assignment returns403,
missing/invalid/wrong-scope credentials401, missing ride404, invalid transition409,
invalid input400 and unavailable/uncertain commit503 with safe replay. Missing
locked rides are normalized as ports.ErrRideNotFound in the adapter; no new SQL
query or datastore error contract was introduced in the application/HTTP layer.

The unsafe DriverService.CompleteRide(ctx, driverID) and pure driver-only shortcut
were deliberately removed. They had no live callers. Existing commands/repositories
remain; assigned completion has one authority. DriverOnlineEvent coordinates are
optional: completion omits them, while explicit valid zero coordinates are retained.
No event supplies accepted GPS freshness.

ride.arrived/ride.started/ride.completed are integrated into EventRouter. Completion
uses the current-state, version-fenced demand projection; old events cannot revive
terminal demand. Driver handlers read current PostgreSQL state and apply revision
fences. Outbox aggregate order/leases/ACK rules are unchanged. Unknown commit is
resolved through authoritative state/replay, without destructive compensation.

## Active-trip tracking and availability

The same authenticated atomic Lua mutation accepts projected BUSY tracking while
retaining accepted location/session/sequence/heartbeat and removing GEO/H3/online
supply. OFFLINE still rejects. No extra PostgreSQL query per GPS or second spatial
index was added. A status change does not reset the accepted sequence.

Completion's ONLINE projection clears heartbeat/matching membership. A subsequent
valid packet under the current session supplies fresh eligibility. Offline intent
and expired/replaced sessions are not fabricated into available supply. Existing
exact-snapshot reconciliation remains. Redis is derived and can lag PostgreSQL;
the claim is not instantaneous cross-datastore consistency. PostgreSQL authorization
and active-assignment checks protect offers/assignment during that lag.

## Lifecycle correctness

| Requirement | Actual evidence | Result |
| --- | --- | --- |
| Authoritative arrival/start/completion | Actual HTTP flows; partial diagnostic14 COMPLETED; independent final state15 COMPLETED | Passed tested paths |
| Authenticated assignment ownership | Real probe foreign driver403, WS-only401, unauthenticated401; unit invalid/expired/body mismatch/input tests | Passed |
| Invalid order/terminal protection | Complete-before-start and start-before-arrival409; arrival/start after completion409; pure domain cancelled/failed cases | Passed |
| Duplicate safety | Duplicate arrival preserves version; completion event count1; old completion preserves newer driver revision | Passed |
| Concurrent completion | Real PostgreSQL first-completion race plus offline command; one effective completion | Passed |
| Safe availability restoration | OFFLINE component test; GoOnline active-assignment rejection; fresh-session packet restores derived supply | Passed |
| Repeated reuse | Old fixture driver3 then6 completed; guarded diagnostic two drivers7 each; final probe one driver8 | Passed correctness; not sustained acceptance |
| BUSY GPS | Real HTTP202 while STARTED, including a new cross-API socket/session | Passed |
| BUSY matching exclusion | Actual Redis GEO/H3/online checks plus service/independent-process integration | Passed |
| Session/sequence fencing | Old writer409; replacement sequence1 accepted; status changes retain sequence; fresh next sequence needed | Passed |
| Completion vs new acceptance | Real PostgreSQL concurrent race, authoritative retry if acceptance loses; one new active assignment | Passed |
| Rollback/unknown commit | Real outbox failure rollback; real commit with injected lost acknowledgement, replay and no duplicate effect | Passed; ACK loss is simulated |
| Dependency recovery | Actual Redis/broker interruption and actual API/worker SIGKILL after commit | Passed targeted scope |
| Multiple markets/concurrency | Two simultaneous STARTED trips, concurrent completion through opposite APIs, completed projection markers drained | Passed |
| Accepted-trip deadline independence | Component accepted ride with expired matching deadline advances through completion | Passed |

Component tests arrange initial database fixtures; actual lifecycle/reuse tests
use application commands and never reset BUSY drivers/ride states to recycle supply.
Fixture deletion after tests is not counted as completion or reuse.

Redis was actually stopped about1.354s; PostgreSQL completion committed while it
was unavailable. Worker restart explicitly exercised startup reconciliation after
restoration; this is not a claim that every missed Pub/Sub instruction is replayed
to already connected sockets. Broker stop was about1.388s; completion persisted and
at least one pending outbox row was observed before restoration. A separate probe
killed API1 and both workers after commit, restarted them, then safely replayed the
command. These are distinct from injected commit-acknowledgement uncertainty.

Before quiescing roles for isolated test fixtures, actual runtime state was15
COMPLETED,2 MATCHING_FAILED and1 CANCELLED; zero conflicting active assignments,
over-budget generations, pending outbox or REQUESTED/MATCHING rides. The group was
Stable/two members/zero lag; both ride.events.dlq high watermarks were0. The snapshot
does not invent a Redis demand count; explicit multi-market and dependency tests
verify the relevant projections. Native/dependency suites use a separate database.

## Generator implementation and limits

The existing harness is extended with STAGE853_LIFECYCLE=1; dispatch-only remains
separate. Fixed worker pools default to8 setup/8 command workers (max32), GPS
request slots16 (max64), driver cap500, full-life ride cap2000, observation cap100000.
GPS phases are reproducible after sorting driver identities; synchronized burst
is an explicit alternate mode. Per-driver sequence handling and bounded requests
continue through BUSY tracking. Command execution/observation is independent per
ride; slow SQL polling cannot globally serialize all acceptances.

Early socket offers are bounded/expired until the actual creation-response ride
ID registers. Unknown messages are not accepted as verified workload offers.
Feasibility counts authorized fixture supply **per market**, assumes100% acceptance
and reserves20%; declared occupancy includes pickup/trip/recovery waits. Deliberate
exhaustion is a separate category with authoritative matching-failed outcomes.
Realistic mode requires explicit timing; accelerated defaults are100ms acceptance,
1s pickup,6s trip and1ms post-completion pause, not real-world trip occupancy.

The configured post delay withholds ONLINE GPS while preserving BUSY tracking;
the packet/completion mutex prevents a packet crossing that simulated pause.
Intentional suppressions are distinct from missed schedules. Client ride ownership
prevents old generator completion bookkeeping from clearing a newer assignment.
Authoritative completed counts are separate from observed/censored eligibility;
reassignment before eligibility observation does not become a fictitious zero-ms
sample. These final generator-only details have focused and full-suite tests;
their sustained execution remains unverified under the user's host decision.

Request-start cohorts preserve draining responses. Bounded categories distinguish
connection, timeout/cancellation/shutdown, transport, auth, session/sequence/status,
rate limit, server/dependency and lifecycle rejection without storing tokens or
bodies. Setup, GPS, ACK, acceptance, arrival/start/completion, eligibility, scheduling,
outstanding work, driver stages/reuse and resource data are retained. HTTP command
timings exclude intentional trip/pickup sleeps; eligibility includes the declared
fresh-GPS cadence/simulation pause and observation granularity, not pure server time.
Worker-bound observation connections are at most32, normally8; application pool
caps remain10/replica. Four app replicas can demand40 connections, plus generator,
sampler1, one-shot migration, separate profile query and administrative reserve
under the local max_connections100. This is a budget, not observed saturation.

The guard now signals stop scheduling, drains bounded work, persists partial/
censored results and returns failure; fallback termination remains bounded. The
earlier interrupted diagnostics used force-stop and lack final client JSON. Do
not reconstruct their missing latencies from server counters. Guard-stop/join,
market feasibility, phase/cohort, concurrent bounds and early-correlation tests
cover final tooling behavior; no guarded workload was retried after the user's
instruction to leave it unverified.

## Sustained readiness workloads

| Drivers | Duration | Actual GPS/sec | Requested rides | Assigned | Completed | Reused drivers | Failures |
| --- | --- | --- | --- | --- | --- | --- | --- |
|1 smoke | Planned60s; guard interrupted | Client final cohort unavailable |2 observed before stop /3 planned|2|2|1|Host guard; not a completed benchmark |
|1 targeted continuation/recovery | Separate bounded functional probes | Not a throughput experiment |One per probe|Passed|Driver reached3 then6 total|1|None in passing probes |
|50 accelerated | Planned600s; about160s sampled counter interval before guard | Client cohort unavailable; server/resource counters retained |14 observed /50 planned|14|14|2,7 each|Host memory below2GiB; not a workload pass |
|100 accelerated | Not attempted |Unverified|100 planned|Unverified|Unverified|Unverified|Left unverified by user instruction |
|Up to500 optional | Not attempted |Unverified|Not issued|Unverified|Unverified|Unverified|Insufficient stable host headroom |
|2 synthetic markets | Bounded functional regression |Not a throughput experiment|2|2|2|Not measured|None |

The partial resource summary has33 contained samples over160.019s of counter
observation, not a completed600s workload. Available host memory reached
1,833,295,872bytes (1748.37MiB). It is not evidence of application capacity failure.
The user chose no further guarded runs. Default5s sampling can miss short peaks;
observer I/O, Docker VM and unrelated host work are included. Idle resource cost
was not remeasured in this readiness task; B.2E's idle39.19relay client SQL attempts/s
remains historical evidence, not a new idle measurement.

## Performance measurements

| Metric | Historical reference | Readiness result | Observation |
| --- | --- | --- | --- |
| Ride-to-offer p95 | B2E328.487ms/317.176ms at50/100,30/60rides | Full-workload p95 unverified; deployed Stage84 single observation292.2632ms | Functional n1 is not comparable pooled p95 |
| Ride creation p95 | B2E29.748/25.030ms | Unverified workload p95 | Forced-stop client JSON unavailable |
| Available GPS p95 | B2E21.692/43.904ms | Unverified workload p95 | Current mode retains all live drivers and simulates pauses |
| BUSY GPS p95 | No historical support | Unverified workload p95; HTTP acceptance/index oracles passed | Do not invent a baseline |
| Arrival/start/completion p95 | No historical commands | Workload p95 unverified; final probe response observations retained | Includes explicit negative and idempotent functional checks |
| Completion→eligibility p95 | No historical support | Workload p95 unverified | Fresh-packet/session recovery proved, not a latency SLA |
| PostgreSQL pool waits | B2E principal0 | Partial observed counter delta0 | Does not certify sustained100-driver behavior |
| Kafka lag | B2E sampled peaks0–1 | Partial sampled lag and offsets retained; final group lag0 | Finite samples, not continuous visibility |

No clean full-lifecycle/dispatch-only equivalence or causal performance improvement
is claimed. Existing producer BatchSize1/RequireAll,100ms polling, two partitions,
pool10/5, H3res8, discovery limits, reservation TTL and recovery schedules remain.
No speculative producer/outbox/index/pool optimization was performed.

## Profiling and diagnostics

Disabled-by-default private literal-loopback profiling supports CPU, heap, allocs,
goroutine, mutex and block capture. Actual profiles were captured; overlong CPU
requests returned400, public API/probe paths404. The idle2s CPU capture had zero
samples: this verifies capture, not hot-path cost. Binary profiles remain private
under .tmp, with hashes/lengths in the evidence JSON. Mutex/block sampling was
enabled only in the separate diagnostic configuration.

The disposable-only Compose override enables pg_stat_statements/track_io_timing;
the top20 aggregated rows were captured with category/query ID, counts, execution
and buffer/I/O statistics, without SQL text/parameters. Idle diagnostic categories
include outbox/offers/drivers/rides; matching hot-path attribution under load is
not established. The collector and runbook prepare it for future authorized runs.
Normal services were restored with profiling disabled before final regressions.

Kafka diagnostics retain per-partition committed/log offsets, lag/sample errors;
backlog/drain is interval-censored by sample timestamps. Redis INFO includes CPU,
memory, clients, commands/network/keyspace and existing location/discovery metrics,
without unrestricted scans. Counts are not wire RTTs or complete query CPU.

## Verification gates and diagnostics

Final gate results are recorded in stage_8_5b_3_readiness_check_summary.json.
Native required-service coverage:370 test/subtest passes across30 packages with passing tests; zero failures.
Linux required-service full race suite:370 test/subtest passes across30 packages with passing tests; zero failures.
Vet, changed-Go formatting, pinned sqlc1.30 zero drift, migration up/down/reapply
through000008, base/profiling Compose validation and diff checks are recorded in
the static summary. No new migration or workflow change was introduced; no remote
CI ran. Runtime tests, race tests, coverage and samples are separate evidence.

```powershell
. .tmp/latency-test-env.ps1
$env:GOMEMLIMIT='512MiB'; $env:GOMAXPROCS='2'
go test -cover -ldflags='-linkmode=internal' -tags=integration -p 1 -count=1 -json ./...
go vet ./...
go vet -tags=integration ./cmd/api
docker build -f .tmp/Dockerfile.stage852b-race -t rideforge-stage853-readiness-race:local .
docker run --rm --network rideforge-readiness_default --env-file .tmp/stage853-race.env -e GOMAXPROCS=2 -e GOMEMLIMIT=512MiB -v rideforge-stage853-readiness-race-cache:/root/.cache/go-build rideforge-stage853-readiness-race:local go test -json -race -tags=integration -p 1 -count=1 ./...
```

Private aliases require PostgreSQL/Redis/Kafka flags all1; no missing dependency is
silently accepted. Windows uses the established internal-linker workaround; Linux
provides full races. Bounded test compiler/runtime settings are not production
tuning. Application roles were quiesced after saving runtime state to prevent
periodic reconciliation racing unrelated integration fixtures. Compile-only or
helper skips are not passes. Exact optional/destructive/helper skips are listed
in the JSON summary; deployed Stage84/Stage85/policy/probe tests ran separately.

Retained diagnostics: first smoke inherited the cancelled setup context in its
socket reader (fixed workload lifetime); another failed duration validation before
timing (subsecond simulation parser corrected). Guarded smoke/small were stopped
by memory safety, not accepted as passes. Two older full-suite assertions still
expected BUSY rejection; both now require accepted tracking, continued exclusion
and preserved sequence order. A final existing-driver probe initially observed an
old ONLINE revision and lost its lone initial packet to the intended newer-status
cleanup; setup now waits for the exact PostgreSQL revision and passes. Initial
failed logs/results remain; none is hidden as a clean latency sample.

## Deployment, readiness and remaining work

No schema migration is needed: existing versions/partial uniqueness suffice.
Two named driver queries were added to SQL source and generated with sqlc1.30.
New routes/scopes/events/BUSY semantics require coordinated APIs/workers; old
workers reject new events and old availability/location code is incompatible.
Rollback must drain compatible work or roll forward a fix, never delete authority
or pending outbox/markers. See the lifecycle runbook for exact contracts and the
profiling runbook for opt-in configuration/private access/overhead.

| Prerequisite | Status | Actual evidence | Remaining action | Blocks B.3? |
| --- | --- | --- | --- | --- |
| Authoritative lifecycle/ownership/reuse | Locally verified | Real commands, repeated drivers, concurrency/rollback/replay | Remote CI/release review | No software blocker for bounded tests |
| BUSY tracking/supply separation | Locally verified | Real Redis/HTTP/reconnect/sequence checks | Broader failure matrix later | No for tested scope |
| Bounded generator and measurements | Implemented/unit verified; partially exercised |14 complete cycles, bounds/correlation/stop/feasibility tests | Validate final configuration under guarded sustained runs | Yes for sustained claims |
| Secure profiling | Prepared and privately verified | Six profile types,400/404 boundaries, pg_stat_statements data | Meaningful loaded profiles on suitable host | Yes before saturation/cost attribution |
| Stable environment/headroom | Not ready | Memory guard triggered;500 not attempted | Host with stable≥2GiB available reserve beyond all services/generator/observer | Yes |
| Current50/100 readiness matrix | Unverified by user choice | Interrupted diagnostics preserved |600s runs with raw cohorts, reuse, error/scheduling/resource gates | Yes before B.3 acceptance |
| Consumer/pool scaling | Existing bounds retained | Two serial consumers/two partitions, nested-read limitation | Review replica/background/connection budgets before scaling changes | Yes for scaling beyond current topology |
| Public-launch product/security/recovery | Not certified | External issuer, broader HTTP auth/cancellation, push, real markets, TLS/backups/replication, Pub/Sub gap and remoteCI gaps remain | Separate authorized work | Separate production/Stage8 gates |

The current host cannot support a stable guarded acceptance conclusion. Reproduce
on a suitably provisioned isolated host using the existing readiness runner and
private environment instructions; retain2GiB guard and record disk/CPU/Docker/
generator/dependency headroom. Do not disable guards, buy infrastructure or start
capacity certification as a shortcut. Details and the current readiness verdict
are in stage_8_5b_3_readiness_report.md.

## Partial resource observations and coverage limits

Only the interrupted50-driver diagnostic is represented here. Observed container
CPU maxima (percent of one core) / Docker memory maxima (MiB) were: API1
2.45/16.68, API2 1.11/17.02, worker1 6.54/13.89, worker2 4.91/15.99,
PostgreSQL16.65/99.44, Redis13.00/9.70, Redpanda8.44/332.60. Generator observed
CPU maximum1.56% of one core and working set about25.15MiB; normalized host CPU
maximum59.67%. These are sampled, shared-host observations, not saturation limits.
The33 lag samples were0; partition offset progression is retained in the resource
summary. Neither short spikes nor whole-run throughput can be inferred.

Coverage results are package-specific and retained in the check summary; this
task does not claim an80% repository-wide threshold. Untested support packages
and optional/destructive skips remain visible. No remote CI was run.

## Final preservation and cleanup

The artifact manifest lists all task-changed source/documentation paths and
hashes, unchanged historical artifact checks and raw evidence identities. No file
from the799-file before snapshot was deleted. The requested earlier readiness
report is archived byte for byte before its current path is updated. All B1 and
B2A-E reports/raw evidence remain unchanged, including the original B2E manifest.

After final native and Linux dependency suites passed, cleanup removed only the
verified rideforge-readiness project, its two labeled data volumes/network,
dedicated stage853 race cache and temporary private race environment. Original
private environment, other projects, source-only reusable images, ignored profile
binaries and saved evidence were retained. No guarded workload was rerun.


## RAM recheck and guarded resumption (2026-12-07)

The user subsequently authorized resuming pending tests if RAM allowed. Initial
available RAM was3,118,825,472bytes (about2.90GiB), above the unchanged2GiB guard.
A freshly compiled current test executable passed the60s smoke:3/3 rides completed
and one driver reused. The50-driver600s run then triggered the RAM guard and
exited nonzero after348.05s. All28 issued rides were assigned and completed;
two drivers completed14 each, with zero conflicting active assignments. The22
remaining planned rides were recorded as not scheduled after the resource stop,
not as failed platform assignments. No missed ride/GPS schedules or observation
drops were reported before the guard. RAM was about1.57GiB at the post-stop check.

The100-driver workload was not attempted. The small run is partial, not a ten-minute
pass: offer p95 390.581ms across28 observations cannot certify sustained capacity.
Smoke offer p95 was9348.472ms across only3 observations, including one delayed
offer; neither sample is a production SLA or clean historical equivalence.
The final generator stop/drain now retained full partial client JSON, unlike the
older interrupted diagnostic. Raw execution/client/resource records and analyzer
summaries are preserved under stage_8_5b_3_readiness_memory_recheck_* with hashes
in the recheck manifest. Earlier evidence remains unchanged.

Overall sustained readiness remains OPEN / ENVIRONMENT-GATED because RAM was
sufficient to launch but insufficient to sustain the declared run. This supersedes
the earlier instruction to leave workloads unattempted; the current blocker is
an observed guard stop. Do not disable guards or start capacity certification.


## Current closure: guarded resumption passed (2026-12-07)

**Readiness preparation is COMPLETE - LOCALLY VERIFIED for the declared bounded
synthetic scope.** This supersedes the earlier environment-gated verdicts in this
report. RAM recheck found3,372,969,984bytes (3.14GiB) available. Both pending guarded
runs completed their full600s measurement windows on fresh disposable volumes,
with two API and two worker processes and unchanged2GiB reserve. No application
or generator source was changed for this retry; the prior370-pass native and
Linux race gates remain the relevant regression evidence.

| Drivers | Measured duration | GPS successes / attempts | Actual GPS/s | Requested / assigned / completed | Reused drivers | Max rides per driver | Result |
| --- | --- | --- | --- | --- | --- | --- | --- |
|50|600s|5999/5999|9.9983|50/50/50|2|25|Passed|
|100|600s|12000/12000|20.0000|100/100/100|4|25|Passed|

Both runs recorded zero workload failures, missed ride schedules, missed GPS
schedules, observation drops, PostgreSQL pool-wait increments, Kafka retry
increments and DLQ-publication increments. Minimum sampled RAM was2.328GiB at50
and2.315GiB at100. Sampled Kafka lag peaked at2/3 respectively; final group was
Stable with two members and lag0. Final100-driver PostgreSQL readback confirmed
100COMPLETED, zero conflicting active drivers and zero pending outbox rows;
DLQ high watermarks were0/0. The50-driver readback confirmed50COMPLETED/zero
conflicting active drivers before its fixtures were reset.

| Metric (ms, p95) |50-driver full lifecycle|100-driver full lifecycle|
| --- | --- | --- |
| Ride to first offer |350.532|326.675|
| Ride creation |46.959|20.235|
| Available GPS |7.838|7.799|
| BUSY GPS |3.822|8.255|
| Acceptance |31.194|6.687|
| Arrival |33.528|29.620|
| Start |10.839|22.814|
| Completion |36.730|36.270|
| Completion to eligibility observation |4938.789|4990.362|

Command timings exclude simulated pickup/trip sleeps. Eligibility includes the
five-second GPS cadence and observation polling. At100drivers the measured-start
completion HTTP cohort has99 samples: one completion starts during drain; all100
rides are authoritatively completed and all100 eligibility observations retained.
Do not silently inflate the measured HTTP cohort. GPS rates combine successful
available/BUSY request-start cohorts; client, sampler and all server resource
summaries are retained. Sampled maxima/minima do not prove absence of short spikes.

Historical B2E dispatch-only offer p95 was328.487/317.176ms; current full-lifecycle
350.532/326.675ms is a different workload and sample duration. No causal latency
improvement, saturation capacity, production SLA or500-driver claim follows.
Optional500 was not attempted. The guard margin remains narrow on this shared
host; every future run still requires its own headroom check and stop guard.

Software, generator and optional private profiling prerequisites are now locally
verified for these bounded tests. Profiling capture/security was verified earlier;
loaded hot-path attribution and scaling experiments belong to separately authorized
capacity work. Stage8.5B.3 capacity certification has not begun. These results
permit planning that next stage within measured/guarded bounds, not production
launch. Trusted issuance, broader authorization, reviewed markets, push and
operational recovery/remote CI remain separate prerequisites.

Evidence: stage_8_5b_3_readiness_memory_recheck3_* includes raw client/resource/
execution records, summaries, PostgreSQL/group/DLQ readback and hashes. Earlier
failed/partial runs and B1/B2 artifacts remain unchanged. The default rpk localhost
listener failed during evidence collection; explicit redpanda:9092 succeeded.
This diagnostic command failure was not a workload or broker outage.
