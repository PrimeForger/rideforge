# Stage 8.5C final failure verification

Date: 2026-12-09. **COMPLETE ? LOCALLY VERIFIED for the declared representative synthetic scope.** This report distinguishes local component, subprocess, deployed, workload and race evidence. It grants no production launch, cloud/HA capacity, exactly-once transport or remote-CI acceptance.

## Preserved reference and scope

Starting branch staging, HEAD `4e2e0e857086454917d6964bc659fd4a8fd4a199`. The initial [source hashes](stage_8_5c_source_before.json) preserve the existing dirty worktree and historical B.1/B.2/B.3 evidence. Stage C changes no matching algorithm, transaction protocol, reservation owner, driver assignment constraint, market authorization, H3 ownership/resolution, Kafka partition count, worker parallelism, outbox polling/lease/backoff, pool tuning or persisted rider policy. Existing reference: two APIs/two workers, two topic partitions, serial consumer, synchronous one-message RequireAll publication, 100 ms relay, advisory reservation TTL 20 s, five total persisted business attempts, ten-second retry, 120-second overall deadline.

Only reproduced connected-delivery/context/registration defects justify production changes. See [audit](stage_8_5c_audit_report.md), [plan](stage_8_5c_implementation_plan.md), [operational readiness](stage_8_operational_readiness_report.md) and [runbook](../runbooks/stage_8_failure_recovery.md).

## Production corrections and reproduction

| Confirmed defect | Failing evidence | Correction and observed rerun |
| --- | --- | --- |
| A valid offer can be missed indefinitely on an already connected socket after a lost Pub/Sub route | `stage85c-connected-red.log`, separate API helper process, real PostgreSQL/Redis, no route, five-second timeout | Existing offer reader adds keyset paging; one API-local bounded sweep shares existing queue/workers. Focused receipt about 1 s; actual HTTP/outbox/Kafka/matching/WS route-suppression rerun received in 519.4768 ms before subscriptions were restored, then reconnected and accepted |
| Queued writer validation outlives caller cancellation | `stage85c-offer-deadline-red.log` | Carry caller context through the queued write; root cancellation and ten-second write bound retained; deterministic regression passed |
| Concurrent registration can produce route owner B/location owner A | `stage85c-registration-red.log`, Redis interleaving barriers | Atomically register the two existing keys with immutable-predecessor CAS; stale command replay cannot overwrite a later owner |
| An older delayed local install displaces a newer connection | Same deterministic registration reproduction | Bounded registration gate covers Redis plus local hub install before welcome; socket writes and offer reads occur outside the gate |

Recovery is best effort: page 128 once per second, query timeout two seconds, queue 256, existing 16 workers, local connections only. Each connection retains at most 32 ride/generation identities, three additional attempts spaced at least two seconds, expiry pruning and validated-ACK suppression. Fresh connections start fresh. A successful socket write is not proof of client receipt. Large pending sets, short offer validity, database failure or queue pressure may prevent a full sweep before expiry. No per-GPS database query, per-driver polling goroutine, new table or scheduler was added.

SQL is in `queries/offer_delivery.sql` and generated sqlc output; adapter/port changes extend the existing reader. No schema migration. Redis keys and authoritative assignment protocol are unchanged. Compatible API rollout/draining is required because old unconditional registration writers cannot implement predecessor fencing.

## Endurance: completed independent 60-minute measurement

Exact measured UTC interval: 2026-12-08 20:22:57.7498237 to 21:22:57.7498237, 3,600 seconds without interruption. Synthetic static dense/two-market accelerated fixture: 500 connected drivers, 3,000 rides, 50 arrivals/minute, five-second GPS, 16 command workers/64 GPS workers, one-second slot wait. No compilation, coverage, race test or injected fault ran alongside this measurement.

All 3,000 rides received offers, were authoritatively assigned, arrived, started and completed. Fifty unique drivers served rides, 46 were reused, maximum 145 rides per driver. This is not a commercial trip distribution or maximum capacity estimate.

| Direct client/observation latency | p50 ms | p95 ms | p99 ms | Observed max ms |
| --- | ---: | ---: | ---: | ---: |
| Request to first offer | 264.943 | 335.157 | 379.732 | 619.407 |
| Request to observed authoritative assignment | 479.399 | 562.866 | 689.615 | 967.243 |

Early/middle/late 20-minute offer p95: 338.890/332.270/334.942 ms (consult qualified raw analysis for exact values). No component percentiles are added. Measured successful GPS observations were 359,993 (99.998/s): available GPS p95 7.795 ms, BUSY GPS p95 4.469 ms. Ride creation p95 was 30.678 ms; acceptance/arrival/start/completion p95 was 20.609/21.835/18.797/28.031 ms. Six completions occurred in drain, so measured-interface counts are separate from all 3,000 cohort completions. Total observations 379,625, measured observations 374,985, zero observation drops, ride/GPS schedule misses, slot/overdue misses or eligibility censors. No slot waits were observed; no measured slot-contention improvement is claimed.

The safety sampler completed 711 samples; minimum available host RAM was 1,085,169,664 bytes, narrowly above the unchanged 1,073,741,824-byte reserve. Minimum free disk was 17,271,357,440 bytes, no sampled OOM flag, maximum collection duration about 7.21 s. Resource peaks are sampled, not continuous maxima.

Final SQL: 3,000 COMPLETED, 43,000 processed markers; zero checked conflicting active drivers, BUSY-without-assignment, over-budget attempts, unauthorized offers, invalid routes, offers beyond deadline, stale active offers, missing reservation owners or pending outbox. Final group stable/lag zero and both DLQ partition end offsets zero. A full logical dump restored into a separate owned database with the same checked business invariants. This does not certify PITR, RPO/RTO, off-host backups or HA.

Evidence lives under `stage85c-endurance/`: original raw JSON (~182 MB), five-second resources, minute growth/runtime snapshots, invariant readbacks, binary hash, dump/restore readbacks and qualified summaries. Original raw and first summaries are retained.

### Measurement defect and qualifications

Boundary metric scraping omitted `process_start_time_seconds`; the analyzer could incorrectly regard two missing identities as unchanged. A failing Go regression and Python missing-lineage regression reproduced this. Capture now includes lineage and analysis censors missing/changed identities; six accounting fixtures and the Go regression passed. Historical artifacts were not rewritten.

Independent hour samples also show small process-start identity shifts. Their cause is not established; they are **censored**, not overridden using apparently healthy sockets or Docker restart counts. Whole-hour reset-safe Kafka retry, pool-wait and histogram totals therefore remain unknown. Use `summary-lineage-qualified.json` and `extended-summary-lineage-qualified.json`, not unqualified zero-counter assertions. Direct client latencies, SQL readbacks and final broker offsets remain separate valid evidence. The legacy final demand text has insufficient command provenance to serve alone as a global demand oracle; subsequent fixtures explicitly inspect actual demand hashes, registry and cell membership. Do not infer a demand guarantee from a nonexistent-key SCARD.

## API, delivery and geographic runtime evidence

Two fleet campaigns exercised 50/100/250/500 reconnect cohorts with jitter and simultaneous scheduled bursts, bounded to 16 concurrent attempts. All eight cases passed in the repeat with continuous unchanged safety guards, per-cohort cleanup and actual API-1 SIGKILL followed by API-2 authenticated reconnection. The repeat's 500-driver cohort p95 elapsed from cohort start was 3,479.902 ms jittered and 1,457.871 ms burst. This includes queue/jitter time, not handshake-only latency. Fourteen samples, minimum available RAM 2,397,732,864 bytes, no sampled OOM; old session GPS rejected and new sequence-one GPS accepted. Initial campaign without full fixture cleanup remains diagnostic and is not pooled with the repeat.

Actual two-market movement passed in 32.88 s after waiting for the existing reservation's real TTL: driver moved to another market via authenticated cross-API GPS, was geographically present but received zero offers without the regional grant, then a reviewed synthetic grant allowed the next durable generation to offer and complete the ride. Terminal demand was inactive. The initial fixture reused a just-completed driver's still-live reservation and timed out; that failure is retained, with no forced deletion or TTL adjustment.

## Uncertain commit and process death

The physical PostgreSQL protocol proxy forwarded COMMIT and dropped its actual successful response by closing TCP. The test asserted the observed drop and durable ride version/event/processed marker before replay, then verified replay and confirmed-rollback cleanup. This is physical lost acknowledgement of the ride.requested?MATCHING transaction; it is not a separately demonstrated lost offer-insert COMMIT reply. The simulated boundary remains a distinct test.

Actual production Consumer/EventRouter subprocesses were killed after real Redis reservation before insertion, and after PostgreSQL commit before handler return/source-offset acknowledgement. Both cases passed in 62.54 s combined. Source offset was uncommitted before kill; replacement consumers advanced it; generation/offers/original marker/outbox were 1/1/1/1 before direct replay; isolated DLQ end zero; real 20-second TTL and old-owner cleanup fencing held. Fixture-only bounded metadata retry handles explicit broker leader/topic startup errors; production producer retry behavior did not change. Earlier topic-metadata fixture failures remain preserved.

## Current failure campaign

Cases use fresh 50-driver/40-ride/120-second synthetic fixtures. Fault establishment, restoration commands, readiness, SQL timeline, group/offset/lag, direct client receipt, final state and guards are separate evidence. Restoration command completion is not dependency health. Final counters crossing restarted roles are censored. All times are local observations, not SLAs.

The scenario matrix below records each workload independently; failed and partial diagnostics remain failed or partial. A RAM-guard-stopped worker-restart attempt completed all 18 submitted rides but scheduled only 18/40; it is PARTIAL/ENVIRONMENT-GATED, not a healthy workload pass. The preflight-only worker-kill attempt executed no fault. An early broker readback used the wrong rpk listener and was corrected before fixture reset; that command failure is not a business failure.

## Cancellation and retained boundaries

Immediate authoritative cancellation and delayed same-aggregate relay eligibility are distinct. The current application has no public cancellation endpoint or supported ride.cancelled router contract. Its placeholder ordering fixture is isolated from the real broker. No end-to-end cancellation notification claim is made and no unsupported event was introduced. Public cancellation/event/projection/client integration remains required before launch.

Existing application-to-concrete-adapter imports and sql.Tx-bearing ports remain documented architectural debt. Stage C adds no application SQL or infrastructure import. H3/GEO discovery, PostGIS containment, route serviceability, durable driver grants and PostgreSQL authority remain separate. Ownerless H3, generation/assignment/offer/expiration/outbox/Kafka/session guarantees are preserved within the executed cases, not a formal proof against every distributed failure.

No remote CI was run or dispatched. No commit, push, cloud purchase, production market activation, trusted issuer, mobile push, payment change or broad lifecycle redesign is included.

## Recovery attribution from isolated runs

Broker-only interruption: readiness was sampled healthy 3.523 s after the explicit
restoration command. A Stable group sampled at +1.523?6.767 s still contained the
pre-fault member identities. It subsequently entered PreparingRebalance. Changed
two-member Stable identity and zero sampled lag were collected at +30.120?35.649 s;
the first queued offer arrived at +30.844 s. For one queued ride, ride.requested
was finalized published at 04:51:41.964636 UTC, while matching.started was written
at 04:52:09.821838: about 27.86 s between acknowledged-publication finalization
and business-event creation. These are approximate PostgreSQL timestamp proxies, not an exact
commit or source-offset trace. Cross-host clock calibration was not performed;
recorded timestamp precision is not a synchronized-clock accuracy guarantee.
Primary direct client duration measurements use elapsed time independently. That ride's delay is not explained by waiting for
its 30-second outbox lease: its request was already finalized published.

Overlapping worker SIGKILL and broker stop: all 40 rides completed, first queued
offer +30.146 s, changed Stable group/zero-lag sample interval +29.655?35.539 s,
readiness +2.839 s. Isolated worker death affected-partition receipt was +22.561 s;
both workers stopped recovered queued receipt at +17.634 s. Actual group member
changes distinguish useful recovery from stale Stable reports or healthy TCP.

The dominant observed broker/overlap wait is consumer-group recovery, consistent
with the pinned reader's 30-second group timing. Publish timeout/backoff, business
retry, offer/reservation expiry and claim leases remain separate possible waits;
no clock/lease/consumer parameter was reduced. The predeclared bounded diagnostic
budgets were 20 s readiness, 75 s useful dispatch and 90 s backlog; the measured
broker/worker cases fit those budgets, not a rider-facing SLA. The exact historical
B.3 combined 51.726 s p95 cannot be causally decomposed from its old evidence and
is not relabeled a clean equivalent baseline or a proven single-root-cause fix.

## Complete Redis-loss deployed recovery ? both cases passed

Each case began with its own fresh guarded one-driver/three-completed-ride smoke.
The actual authenticated lifecycle probe then held another ride STARTED/BUSY and
created a separate active-demand no-supply ride. After Compose ownership checks,
MULTI/FLUSHALL/DBSIZE/EXEC on the owned Redis returned zero keys inside the same
atomic operation. Socket/location registrations and historical available supply
were absent. PostgreSQL ride/driver authority was retained.

| Case | Reconstruction observation | Process evidence | Final business evidence |
| --- | --- | --- | --- |
| Workers kept running | BUSY status observed 204.864 s after flush, within the existing 300 s periodic interval | All four API/worker PIDs and restart counts unchanged | Probe passed in 218.62 s; trip COMPLETED, no-supply MATCHING_FAILED at generation 5, terminal demand not resurrected |
| Both workers restarted | BUSY observed 14.740 s after flush, about 0.431 s after restart command completion; active demand reconstructed | API PIDs unchanged, both worker PIDs replaced | Probe passed in 34.15 s; trip COMPLETED, no-supply MATCHING_FAILED at generation 5 |

Both probes performed actual fresh authenticated cross-API WebSocket registration,
old-session GPS rejection (409), fresh sequence-one BUSY GPS acceptance (202), zero
BUSY GEO/H3/online-supply exposure, authoritative completion, new HTTP location
session and fresh GPS restoring ONLINE eligibility, duplicate completion and stale
arrival/start rejection. No historical coordinate was promoted to fresh supply.
Final global demand hashes and cell memberships were inactive/zero; outbox zero;
checked SQL conflict/authorization/generation/deadline/owner violations zero. Both
cases had four COMPLETED rides including the smoke and one MATCHING_FAILED ride.
Resource samplers completed 41 and 9 samples. This is actual full derived-data loss,
not a claim that ephemeral sessions, delivery ACKs or reservations are recoverable.
It does not certify arbitrary ancient replay after all tombstones are lost.

The exact separately gated component tests also passed earlier against disposable
services: TestStage83CRedisRestartPhased prepare ? empty Redis restart ? verify,
TestLocationAfterActualRedisRestart with the explicit owned-container flag, and
TestStage83CIndependentWorkerProcessesAndCrashRetry. Earlier untagged commands ran
zero tests and remain excluded from pass counts.

## PostgreSQL fault: client resumption is a separate phase

The first outage workload finished 25 rides and left 11 valid ACCEPTED/STARTED rides
after synthetic clients stopped on errors; that diagnostic was captured before
reset and is not a recovery pass. In the second equivalent outage, four create
requests failed and 36 rides existed; the generator completed 26 and left ten
active trips. A separate recorded client phase resumed those ten through actual
authenticated arrival/start/completion commands plus duplicate completion. All 36
became COMPLETED with no active assignment, pending outbox, active demand or checked
SQL invariant violation. The original workload remains failed (14 errors including
503/transport/assignment-observation failures); resumption does not turn it into a
healthy-load benchmark. No SQL state update or BUSY-driver recycling was used.

## Fault-time delivery limits

The Redis process-interruption workload completed all 40 rides but failed its GPS/
eligibility workload checks (56 missed GPS schedules and three eligibility checks).
Three main-DLQ records were observed. Retained runtime logs show offer delivery
failed after routing evidence was lost and the configured push provider was absent.
These are delivery/dependency/configuration failures, not no-supply business events;
no blanket zero-DLQ claim is made for Redis loss. The explicit fresh-session probes
above verify client recovery. Mobile/background push remains out of scope.
Controlled Redis CLIENT PAUSE ALL for five seconds completed all 40 rides with nine
missed GPS schedules and zero final DLQ records: useful fault evidence, failed
healthy-workload assertion. All original failures, resources and final readbacks
are retained separately.

## Startup, shutdown and configuration ? executed operational drill

With dependencies healthy, all four roles were gracefully stopped in 4.395 s
and reported exited/0. They were started directly before PostgreSQL/Redis/Kafka;
all remained unready. PostgreSQL-only restoration kept all unready. Adding Redis
allowed both APIs to become ready while workers remained unready for Kafka. After
broker restoration, all roles became ready and the two-member group stabilized.
Restart counts show supervisor retries, not an in-process startup retry guarantee.
The corrected independent read-only VM safety probe remained available while
dependencies were stopped: 11 complete samples, unchanged resource protections,
no guard error. The initial harness omitted disk/OOM telemetry and correctly
aborted while RAM was healthy; owned containers were restored and that failure
was retained. No application timeout or configuration was changed.

An actual SIGTERM/20-second-grace API-1 shutdown with 50 authenticated sockets
passed bounded API-2 reconnection and old/new GPS fencing. Sixteen workers, burst
cohort 130.214 ms total, cohort-relative welcome p95 121.695 ms, no fixture failure.
This small graceful case is not pooled with SIGKILL cohorts. Actual subsequent
HTTP/outbox/Kafka/matching/cross-API WS/acceptance flow passed in 0.51 s, with offer
receipt 146.972 ms after request. An isolated network-disabled container with an
invalid runtime role exited 1 with the expected configuration error.

Exact arbitrary-instruction API kills during every lifecycle commit boundary
are not claimed. Physical uncertain-commit, concurrent repository lifecycle tests,
consumer subprocess kills, loaded dependency interruption and graceful/forced
process cases are distinct representative evidence classes.

## Correctness invariant evidence

| Invariant | Tested scenario | Authoritative evidence | Result |
| --- | --- | --- | --- |
| One active assignment per driver | Endurance, concurrent lifecycle tests and isolated dependency/process faults | PostgreSQL uniqueness and final conflict oracle | Zero checked conflicting assignments |
| Matching generation and attempt budget | Actual reservation/commit subprocess death, replay, Redis-loss no-supply rides | Before-repair generation/offer/marker/outbox counts; terminal generation five | Retained in executed cases |
| Regional authorization | Actual cross-market movement/no grant ? reviewed grant; repository grant/route revocation regressions | Zero unauthorized offers in declared fixtures; authoritative acceptance tests | Retained; finite spatial recall remains |
| Offer validity | Keyset paging/current-writer stale-generation/deadline/session tests | PostgreSQL current ride/generation/deadline eligibility plus socket readbacks | Invalid delivery suppressed in tested cases |
| Reservation ownership | Real acquisition/TTL/crash/stale cleanup fixtures | New owner survives old release; committed owner retained across uncertain outcome | Retained; Redis remains advisory |
| Durable event processing | Physical COMMIT reply loss and actual consumer kills before source acknowledgement | Durable marker/state before replay; replacement offset advancement; isolated DLQ zero | No duplicate effective business work in tested cases |
| Outbox aggregate order/token fencing | Real PostgreSQL claim/lease/takeover/backoff tests; loaded broker restoration | Same-aggregate head selection and stale-token rejection | Retained; late transport duplicates remain possible |
| Demand versioning and terminal cleanup | Full Redis loss with/without workers, movement, fault client resumption | Actual per-ride active hashes, registry/cell membership and terminal PostgreSQL state | Checked terminal demand inactive; no periodic resurrection |
| Session and location ordering | Atomic registration interleavings, API failover cohorts, post-loss BUSY tracking | Redis owners plus old GPS 409/new sequence-one GPS 202 | Retained; lost evidence requires fresh client registration |
| Lifecycle replay/safe reuse | Endurance 3,000 completions, concurrent repository tests, actual resumed fault clients | One effective completion and active-assignment protection; authoritative final states | Retained in executed scope |
| Independent matching deadline | Existing real PostgreSQL deadline worker and policy/runtime regressions | Terminal state committed before future retry is due | Retained; public cancellation notification is not implemented |
| Shutdown/recovery | Graceful four-role stop, active-socket SIGTERM, SIGKILL/restart and startup-order drill | Exit/readiness/group/client/state readbacks | Bounded observed shutdown and recovery; not every instruction boundary |

## Failure scenario matrix

| Scenario | Fault mechanism | Workload | Recovery observed | Correctness result | Remaining limitation | Verdict |
| --- | --- | --- | --- | --- | --- | --- |
| worker_kill-attempt2 | Actual owned container fault | 40 offered / 40 completed | Final {'COMPLETED': 40}; DLQ end 0 | Checked SQL conflicts/authorization/owners zero | Small synthetic load; group/readiness are sampled | PASS bounded workload/readbacks |
| worker_restart | Actual owned container fault | 18 offered / 18 completed | Final {'COMPLETED': 18}; DLQ end 0 | Checked SQL conflicts/authorization/owners zero | Only 18/40 submitted; no full-duration pass | PARTIAL / RAM guard |
| both_stop | Actual owned container fault | 40 offered / 40 completed | Final {'COMPLETED': 40}; DLQ end 0 | Checked SQL conflicts/authorization/owners zero | Small synthetic load; group/readiness are sampled | PASS bounded workload/readbacks |
| broker | Actual owned container fault | 40 offered / 40 completed | Final {'COMPLETED': 40}; DLQ end 0 | Checked SQL conflicts/authorization/owners zero | Small synthetic load; group/readiness are sampled | PASS bounded workload/readbacks |
| redis | Actual owned container fault | 40 offered / 40 completed | Final {'COMPLETED': 40}; DLQ end 3 | Checked SQL conflicts/authorization/owners zero | 56 GPS misses; 3 eligibility failures; delivery DLQ with no push provider | FAIL workload; diagnostic recovery only |
| postgres | Actual owned container fault | 40 offered / 25 completed | Final {'STARTED': 2, 'COMPLETED': 25, 'ACCEPTED': 9}; DLQ end 0 | Checked SQL conflicts/authorization/owners zero | 11 active trips remained before fixture reset | FAIL workload; diagnostic recovery only |
| postgres-attempt2 | Actual owned container fault | 40 offered / 26 completed | Final {'STARTED': 2, 'COMPLETED': 26, 'ACCEPTED': 8}; DLQ end 0 | Checked SQL conflicts/authorization/owners zero | Separate API resumption completed all 36 created rides; original benchmark stays failed | FAIL workload; diagnostic recovery only |
| redis_delay | Actual owned container fault | 40 offered / 40 completed | Final {'COMPLETED': 40}; DLQ end 0 | Checked SQL conflicts/authorization/owners zero | 9 GPS misses | FAIL workload; diagnostic recovery only |
| overlap | Actual owned container fault | 40 offered / 40 completed | Final {'COMPLETED': 40}; DLQ end 0 | Checked SQL conflicts/authorization/owners zero | Small synthetic load; group/readiness are sampled | PASS bounded workload/readbacks |

## Recovery measurements

| Scenario | Outage duration? | Readiness recovery | First recovered dispatch | Backlog drain? | Final outcome |
| --- | --- | --- | --- | --- | --- |
| worker_kill-attempt2 | 6.464 s? | first post-restore probe | 22.561 s queued offer | 20.714?27.413 s collection interval? | 40 workload completions |
| worker_restart | 6.183 s? | first post-restore probe | not observed queued offer | 3.650?9.182 s collection interval? | 18 workload completions |
| both_stop | 7.815 s? | first post-restore probe | 17.634 s queued offer | 13.998?20.283 s collection interval? | 40 workload completions |
| broker | 7.841 s? | 3.523 s | 30.844 s queued offer | 30.120?35.649 s collection interval? | 40 workload completions |
| redis | 7.953 s? | 3.337 s | 2.156 s queued offer | 0.156?6.693 s collection interval? | 40 workload completions |
| postgres | 8.930 s? | 3.315 s | not observed queued offer | 5.616?10.529 s collection interval? | 25 workload completions |
| postgres-attempt2 | 9.181 s? | 3.639 s | not observed queued offer | 2.218?7.489 s collection interval? | 26 workload completions |
| redis_delay | 7.468 s? | first post-restore probe | not observed queued offer | 3.892?10.231 s collection interval? | 40 workload completions |
| overlap | 7.609 s? | 2.839 s | 30.146 s queued offer | 29.655?35.539 s collection interval? | 40 workload completions |

? Injection-command completion to explicit restoration-command completion, not a calibrated continuous dependency-down duration. Process death/restart and dependency readiness are separate recorded boundaries. Redis-delay restoration used a successful PING after the finite pause. Readiness snapshots begin before their HTTP probes, so a first post-restore probe does not establish zero latency.

? First fully post-restoration sampled Stable/zero source-lag collection interval; it is a broker backlog proxy, not continuous peak lag or proof all application/client work completed. Final PostgreSQL unpublished-outbox checks are separate. For broker-only recovery the early Stable membership was stale; changed-member stabilization is reported in attribution above. A null queued cohort means no matching assigned ride requested in the selected outage cohort, not instant dispatch. All active client trips from the second PG attempt were separately resumed, as recorded above.

## Final current-source gates and remaining closure work

Current native required-service integration-tag suite: 397 test/subtest passes,
zero failures, 11 explicit opt-in/helper skips. Current dependency-backed Linux
race suite: 397 passes, zero failures, the same 11 skips. Skips are not passes;
the separately executed runtime/phased cases are documented above. The policy
runtime opt-in itself was not rerun in Stage C. Both default and integration vet
passed. Raw aggregate statement coverage is 41.65%, not a claimed global 80%;
the new connection recovery and sweep files have 97.92% and 88.46% coverage.
Pinned sqlc v1.30.0 generation passed with zero drift. All 27 changed Go files
are formatted; 30 original formatting-drift files remain unchanged. Six analyzer
fixtures, resource guard fixtures, controller parsing and Compose validation passed.
Git whitespace validation passed as the workspace owner after the sandbox account
hit Git ownership protection; no safe-directory configuration was changed.

The separate moving-driver diagnostic completed all 45 rides over 900 measured
seconds plus drain: 100 drivers, 15-second pickup, 180-second trip, balanced
ingress and distributed/moving GPS. Offer p50/p95/p99 was
253.571/358.174/524.883 ms. All 18,000 measured GPS requests succeeded, no schedule
misses or workload failures; minimum sampled available RAM 3,468,255,232 bytes.
Generator occupancy including its overhead budget was 10.005 drivers; observed
BUSY maximum ten. Final SQL violations/pending outbox and actual demand membership
were zero. These results are separate from accelerated capacity.

Actual API SIGKILL during completion also passed: the authenticated request was
observed waiting on a row lock held by the uniquely tagged test backend, bound to
API1's address. The client received RemoteDisconnected, while PostgreSQL retained
STARTED/version5/BUSY/zero completion events. After verified holder cancellation
and API recovery, the existing client probe completed through API2 and replayed
safely through API1: COMPLETED/version6/one completion event. Cleanup errors were
empty; final four rides COMPLETED, pending outbox/demand/DLQ zero.

Preservation checks found no missing original path among 1,113 starting files,
437 historical audit artifacts unchanged, migrations/workflows unchanged, and
protected matching, reservation-cache, ride repository, outbox and Kafka runtime
files unchanged. Remote CI was not run or dispatched.

Evidence packaging completed: 710 artifacts (~29.8 MB stored), with original/stored hashes in [the manifest](stage_8_5c_evidence/manifest.json). The owned disposable stack was removed; unrelated container IDs were preserved. Historical artifacts and failed attempts remain available. Stage C closes only for this representative local architecture scope; partial/fault-time workloads, counter censoring and production prerequisites remain explicit.

## Final acceptance boundary

The 60-minute accelerated and 15-minute moving/longer-trip workloads passed. Required-service native and Linux race gates passed. Local architecture acceptance excludes unimplemented public cancellation notification, mobile/background push, trusted production identity, HA/PITR/off-host operations, remote CI and cloud/commercial capacity. Exact historical recovery attribution, whole-hour reset-safe counters and a full-duration graceful-worker-restart benchmark remain unverified; the actual restart/recovery was observed before its RAM-guard stop. No failed workload is converted into a pass. See [final acceptance](stage_8_final_acceptance_report.md).
