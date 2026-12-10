# Stage 8.5B.3 readiness implementation plan

Date: 2026-12-07. Defined before new implementation/results. This is readiness
preparation, not capacity certification. Preserve the existing dirty staging tree
and historical B1–B2E artifacts using the before manifest.

## Confirmed gaps and selected design

The existing ride state machine already permits ACCEPTED→ARRIVED→STARTED→COMPLETED.
RideService lacks these commands; DriverService.CompleteRide updates only the
driver and has no callers. Driver GetByIDTx currently does not lock. GoOnline
can overwrite BUSY status. GPS Lua permits only ONLINE. Existing revision-fenced
status projection removes spatial membership/heartbeat and requires a fresh GPS
packet; preserve that policy for completion. No new schema/state/scheduler needed.

Extend RideService with assigned-driver lifecycle commands using existing ports.
Lock ride then driver, apply domain transitions, atomically save ride/driver and
outbox events. Exact-state duplicates return current state without revisions or
events; out-of-order/stale transitions reject. Completed-ride replay never touches
its driver, even after another assignment. Complete BUSY→ONLINE, preserve OFFLINE;
ONLINE is durable availability intent, not proof of live matching presence. Require
a new authenticated packet before supply restoration; never synthesize freshness.
Remove the unsafe driver-only application completion path. Guard GoOnline against
any active assignment under the driver lock. No fare/OTP/proximity/payment policy.

Reuse HS256 verifier/key but require a distinct rideforge-driver-lifecycle audience
for arrival/start/completion and authenticated accept/reject. WS-only credentials
do not acquire command scope. Identity is sub, never body driver_id. Trusted
issuance remains a launch prerequisite. Keep HTTP transport and existing errors.

Allow authenticated BUSY GPS through the same atomic script/session/sequence
pipeline. Keep metadata/session/heartbeat, remove GEO/H3/online supply. No new
tracking index or database query per GPS. OFFLINE remains rejected. Terminal
events and current-state revision projection keep demand inactive/recovery safe.

## Generator and diagnostics

Extend the current Go harness/collectors with bounded concurrent setup, seeded
per-driver GPS phases (explicit burst option), bounded independent ride lifecycle
execution, early-offer correlation and configurable synthetic timings. Preserve
request-start cohorts/draining and historical dispatch-only mode. Record offered,
achieved, missed/censored work, busy/available GPS, completions/reuse/eligibility,
setup/drain/resource/failure categories. Validate occupancy feasibility rather than
confusing insufficient supply with infrastructure capacity. No direct state reset.

Add disabled-by-default Go profiling on an explicit loopback listener with bounded
CPU/trace-style work, private mux, configurable mutex/block sampling, shutdown and
security tests. Prepare a disposable-only pg_stat_statements override and bounded
aggregate collector; preserve Kafka/Redis resource diagnostics and sampling limits.
No production pool/partition/polling/discovery/recovery knob tuning.

## Test-first and verification

Red→green domain/command ownership/order/duplicate tests, real PostgreSQL atomic
rollback/concurrency/old-completion tests, real Redis BUSY/session/revision/index
tests, HTTP scope/input tests, generator scheduler/correlation/cohort tests and
profiling configuration/access tests. Use sqlc1.30 for two query additions; verify
drift. No schema change expected, so no new migration.

Use disposable two API/two worker/PostGIS/Redis/Redpanda topology. First prove one
driver completes three rides and multi-market concurrent reuse through actual
interfaces, then targeted outage/restart/replay and existing Stage8 regressions.
Predeclare accelerated synthetic timings: accept delay100ms, pickup1s, trip6s,
post-completion next GPS at five-second cadence, bounded command/setup workers.
Principal readiness:50drivers/5rides-min and100drivers/10rides-min,10s warm-up,
600s measured each where host guards allow; timing values fixed before collection.
Maintain2GiB host available-memory guard and stop unreliable generation/resource
escalation. If host cannot safely sustain a level, retain evidence and mark it
unverified, with reproduction instructions. Optional500 is not required on an
unsafe host. Profiles are separate diagnostics, not pooled with principal runs.

Run full required-service tests/coverage/vet, Linux dependency-backed races,
Compose/diff checks; distinguish skips, simulations, process kills and remote CI.
Document lifecycle lock/availability/auth contracts, coordinated rollout (old
workers reject new events and old Lua rejects BUSY), rollback constraints,
profiling access/overhead and separate software/generator/environment readiness.
No sustained B3 capacity, public cancellation, authentication platform or unrelated
optimization is included.
