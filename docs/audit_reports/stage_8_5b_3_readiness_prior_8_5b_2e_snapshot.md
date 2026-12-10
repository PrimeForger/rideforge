# Stage 8.5B.3 capacity-testing readiness

Date: 2026-12-07. Source audit completed; consolidated Stage8.5B.2E measurements
and gates are recorded separately. This document proposes preparation, not an
implementation or completion of Stage8.5B.3.

## Current verdict

**Sustained full-lifecycle capacity testing is blocked.** Dispatch-only runs with
independent drivers can continue within the existing fixture budget. They cannot
certify indefinite dispatch throughput, full-trip capacity or production readiness.
The minimum missing lifecycle and generator work below must be completed before
a sustained reuse/cost/scaling claim.

## Authoritative lifecycle evidence and minimum correction

`Ride.AssignDriver` and `DriverResponseService.HandleDriverAccepted` persist an
authoritative assignment. `ride/status.go` permits ACCEPTED→ARRIVED→STARTED→
COMPLETED, but `RideService` currently implements creation and matching start only.
`internal/transport/http/routes.go` has accept/reject and driver online/offline/GPS
routes; there are no arrival, trip-start or completion routes/use-case commands.
No live caller of `DriverService.CompleteRide` exists in source.

The existing `DriverService.CompleteRide(ctx, driverID)` loads only a driver,
calls the pure driver's unconditional BUSY/other-state→ONLINE setter, saves it,
then projects availability to Redis. It has no rideID, ride ownership/state check,
ride COMPLETED transition or completion outbox event. It cannot safely provide
the lifecycle needed for reusable load fixtures. The partial unique index
`idx_rides_one_active_assignment_per_driver` correctly continues to cover that
driver's ACCEPTED/ARRIVED/STARTED ride. Resetting only the driver would leave the
old active assignment and make subsequent authoritative acceptance fail.

The minimum correction is a ride-scoped, authorized completion use case that
validates the current ride/driver and STARTED state, locks in the established
ride/driver order, and commits the terminal ride, appropriate driver availability
revision and required outbox events together. Supply projection must use the
existing revision/session/fresh-GPS rules, without inventing fresh location data.
Arrival/start orchestration is also needed to reach STARTED through the real
application path. Reuse existing repositories, domain transitions, transaction
port and projections. Integrate any new event into the router, idempotency,
metrics and demand/recovery handlers. Define product-sensitive offline/cancellation
behavior before implementing it; do not infer payment/refund rules.

Required tests before using this path to recycle drivers:

- Valid arrival/start/completion/next assignment through actual interfaces.
- Duplicate and stale commands, incorrect driver/ride ownership and wrong states.
- Completion versus cancellation/offline/acceptance and competing next rides.
- Rollback before commit, process death and replay after commit before acknowledgement.
- Redis projection failure/recovery, newer availability revisions and obsolete GPS
  sessions; no spatial eligibility until valid fresh evidence exists.
- Old ride terminal, one active assignment per driver, no duplicate terminal event,
  no demand resurrection, and a second ride accepted without database bypasses.

No lifecycle fix, manual BUSY reset or forced completion was used in Stage E.

## Generator readiness

The current harness bounds drivers to500, rides to100, and one-use rides to
drivers/3. Overall context is ten minutes; the benchmark executable has an
eight-minute test limit. It creates drivers and awaits each ONLINE projection,
WebSocket welcome and initial GPS sequentially. A single periodic ticker starts
one goroutine per active driver simultaneously, waits for that batch, and can
coalesce ticks if a batch overruns five seconds. This is burst-shaped traffic,
not evenly staggered arrivals. Assigned-command drivers stop GPS; `location_atomic.go`
currently accepts only ONLINE locations, so connected-driver count and actual
GPS rate diverge as rides are assigned. Sending BUSY locations or recycling drivers
by SQL would not repair that business limitation.

Stage E corrects request-start cohort accounting and drains bounded HTTP calls,
adds setup/session/ACK/acceptance timing, and measures native generator CPU/memory.
It does not increase those workload limits or redesign generation. The actual
source uses net/http; no Fiber transport was introduced in this stage.

Before1000/5000-driver tests, provide configurable but bounded setup concurrency,
connection/socket budgets, independent scheduling with explicit tick/arrival loss
accounting, adequately sized reusable HTTP connections and bounded result/offer
queues. Keep authentication/session identity real. Prove generator headroom using
a controlled target and measure its scheduling latency, failures, CPU and memory.
Preserve valid measurement boundaries and never discard failed/censored requests.
The coordinator currently serializes acceptance plus nominal100 ms SQL polling;
this can itself delay automated acceptance under bursts. It also drops offers not
yet mapped to a creation response; add a deterministic test of that ordering race
before relying on it at substantially higher concurrency. A separate generator
host/process may be sufficient; no distributed load platform is justified yet.

## Profiling and infrastructure boundaries

Current application metrics expose Go heap/goroutines/GC, process memory/CPU,
bounded dispatch/outbox counters and PostgreSQL pool state. Source has no imported
net/http/pprof routes or configured mutex/block profile sampling. The final
disposable PostgreSQL image has no pg_stat_statements extension; pg_stat_database
and table counters provide aggregate activity, not per-query latency attribution.
Stage E's read-only sampler supplies periodic Kafka offsets/lag, Redis INFO/network
and Docker/host/generator resources. Finite snapshots cannot reveal every peak or
short lag/lock spike; the benchmark shares a physical host with Docker and other
workloads.

Prepare access-controlled, opt-in CPU/heap/goroutine/block/mutex capture and
reviewed PostgreSQL query aggregation for Stage B.3. Keep profiling ports private
and profile separately from primary timing runs. Record sampling overhead, clock
boundaries and image/source identities. Do not expose unrestricted pprof publicly
or add another monitoring platform.

Two topic partitions and one synchronous handler per consumer bound dispatch to
two simultaneous handlers across the current two workers. More workers alone
cannot raise that Kafka parallelism. Every app replica caps its PostgreSQL pool at
ten open/five idle: four replicas can demand40 connections, plus generator,
migration, monitoring and operational access. The PostgreSQL default max is100
in this topology. Matching holds its connection and ride/route locks during
external work and can need another pooled read; the prior ten-way component pool
test is a future concurrency constraint, not today's actual worker execution.
Retain the discovery-vs-whole-transaction timeout distinction.

Worker replicas also run overlapping outbox, deadline, heartbeat and derived-state
recovery loops. Their fences protect correctness, but polling/reconciliation cost
can grow with replicas even when extra consumers have no partitions. Measure that
cost before any partition/concurrency/pool changes. Redis remains standalone and
shared; current multi-key/dynamic-cell Lua assumptions are not Redis Cluster ready.
WebSocket routing is per authenticated current session with bounded queues and
PostgreSQL reconnect recovery, without geographic ownership.

## Prerequisite classification

| Prerequisite | Evidence / minimum action | Required stage | Blocks sustained full-lifecycle capacity? |
| --- | --- | --- | --- |
| Authoritative arrival/start/completion and safe supply restoration | Missing ride-scoped orchestration; implement and test the atomic flow above | Before sustained lifecycle testing | Yes |
| Scalable, validated generator and workload shape |500-driver/100-ride guards, sequential setup, burst GPS, one-use budget and shared host | Before requested higher/sustained loads | Yes for those loads |
| Profiling/query attribution and isolated resource accounting | Metrics available; pprof/block/mutex and pg_stat_statements absent | Before saturation/cost attribution | Yes for defensible saturation/cost conclusions |
| Consumer/partition/pool budget review | Two serial consumers, ten connections/replica, nested reads; no knob changed here | Before horizontal scaling/concurrency changes | Yes for those changes |
| Public rider cancellation and timely notification | No cancel route; authoritative repository transition can wait for matching lock; delayed ordered retry can defer notifications | Final Stage8/public product acceptance | No for bounded dispatch-only verification |
| Connected-driver delivery during Pub/Sub gaps | Subscription resumption does not replay missed instructions to already connected drivers; reconnect reads pending PostgreSQL offers; bounded queue can drop with metrics | Final delivery reliability/Stage8 and launch | Not a healthy dispatch benchmark blocker; fault-test and track |
| Trusted token issuance and broader HTTP authorization | Verifier exists; synthetic tests sign tokens; several command routes have no identity/ownership auth | Before public launch | No for isolated synthetic tests |
| Push provider | Current push adapter returns ErrPushUnavailable | Before product requires offline/mobile delivery | No for connected test clients |
| Reviewed markets and legal/regulatory authorization | Tests use synthetic polygons/routes/grants only | Before real market activation/public launch | No |
| Broker replication, database backup/restore, TLS and deployment security | Single broker/replica demo; ephemeral local volumes/HTTP are not a production durability/security exercise | Before public launch and applicable Stage8 recovery acceptance | No for disposable local evidence |
| Remote CI and broader failure matrix | Worktree is uncommitted; no remote job executed here; targeted tests are not exhaustive disaster recovery | Final Stage8/release acceptance | No for local Stage E closure |

## Recommended preparation and proposed workload matrix

First complete and regression-test authoritative lifecycle reuse. Next validate a
bounded generator with enough supply, precise failure accounting and independent
resource headroom. Then add secure profiling/query attribution and establish
resource limits, images, background schedules and replica/connection budgets.
Only then execute separately approved Stage B.3 step loads, retaining normal
correctness/recovery checks and explicit stop conditions.

| Proposed later level | Drivers | Nominal GPS/s | Proposed rides/min | Validation before increasing |
| --- | ---: | ---: | ---: | --- |
| Lifecycle smoke |50|10|5| Real completion and repeated next assignment, no active-row leak |
| Moderate steady |100|20|10| Stable offered/achieved rates and queues; generator headroom |
| Launch-oriented |500|100|50| No missed schedules, bounded memory/connections and backlog drain |
| Scale step |1000|200|100| Profiling explains saturation; independent generator validated |
| Large step, conditional |5000|1000|500| Prior step stable and resource budgets reviewed |

Use a predeclared warm-up and meaningful steady period (for example five minutes
warm-up and30 minutes steady after lifecycle/generator preparation), with approved
synthetic trip-duration behavior. These are proposed test settings, not product
waiting-time policy or promised capacity. Stop escalation on unreliable generation,
resource exhaustion, correctness failure or non-draining backlog. Future larger
stress levels require evidence from these steps and separate authorization.

No Stage8.5B.3 execution, production sizing or infrastructure purchase decision is
included in this report. Final Stage E results refine observed resource risks in
its acceptance report without changing these source-backed prerequisites.

The completed Stage E baseline assigned90/90 principal rides at pooled offer p95
328.487/317.176ms for50/100 drivers. The500-driver probe was not attempted because
the shared host failed its2GiB available-memory guard. These bounded results do
not remove the prerequisites above; see [the final acceptance qualifications](stage_8_5b_2e_verification_report.md).
