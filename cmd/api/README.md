# API Server Entrypoint (`cmd/api`)

## Purpose

Runs one explicit `api` or `worker` role with independent startup, readiness, and graceful shutdown.

## Public Interface

Executable entrypoint (`main()`). The API role serves REST and `/ws/driver`; both roles serve `/livez`, `/readyz`, and `/metrics` on `PROBE_ADDR`.
When metrics are enabled, each process also registers live PostgreSQL pool gauges. The opt-in Stage 8.5B integration harness exercises a disposable two-API/two-worker deployment; it is not part of the production binary.

## Dependencies

Relies on `internal/bootstrap` for dependency injection, `internal/transport/http` for HTTP/WS routing, `internal/infrastructure/observability` for telemetry, `internal/infrastructure/kafka` for consumers, and `internal/infrastructure/outbox` for event publishing.

## Invariants & Gotchas

Stage 9 API roles bootstrap Firebase once, install the default-deny boundary and expose metrics only on private probes. Worker roles use PostgreSQL authorization and do not initialize Firebase. The new integration-tag Stage9 tests use official emulator phone fixtures and real independent API/worker processes; historical Stage8 deployed tests still require their historical deployment contract and are not evidence for Firebase authentication. docker-compose.stage9.yml is an isolated test topology.


Stage 8.5B.2E benchmark observations use a bounded request-start cohort and drain
in-flight GPS calls under five-second I/O contexts. Setup/session, GPS, client ACK
write and acceptance HTTP timings remain distinct from PostgreSQL assignment.
Raw measurement_version2 fixes old counter-boundary/shutdown artifacts; historical
files remain unchanged. `stage85b-run.ps1 -TestBinary <precompiled test executable>`
avoids compilation during measurements; optional -PhaseFile records sampler phases.
Assigned drivers stop the ONLINE-only GPS workload; nominal cadence differs from
achieved updates as supply becomes BUSY. No driver is recycled by the benchmark.
The opt-in Stage 8.5B harness also checks overlapping rides, insufficient authorized supply, and terminal no-supply state plus inactive demand; these are disposable synthetic integration scenarios, not production data seeding.

`RIDEFORGE_ROLE=api` starts HTTP/WebSocket, the Redis offer-route subscriber, and local surge refresh. `RIDEFORGE_ROLE=worker` starts Kafka consumption, outbox publication, offer expiration, heartbeat recovery, H3 reconciliation, and demand reconciliation. Worker offer routing uses Redis and the PostgreSQL offer reader; it does not require a local socket. The subscriber confirms its Redis subscription before API traffic starts and is closed on SIGTERM to interrupt a blocked receive.
An API listener bind failure also closes the subscriber before waiting for startup goroutines.

Readiness requires PostgreSQL and Redis checks, plus the API's active route subscription or the worker's Kafka topic metadata. Liveness is independent of transient dependency loss. Unexpected critical-loop exits fail the process. SIGTERM marks the process unready, cancels work, closes sockets or consumer, and waits up to `SHUTDOWN_TIMEOUT`. Uncommitted Kafka work and unfinished outbox claims remain replayable.

Worker composition passes `Config.OutboxPollInterval` to the relay (default 100 ms). The benchmark's optional `STAGE85B_READY_FILE`/`STAGE85B_RELEASE_FILE` barrier pauses after supply readiness for disposable dependency-failure tests; ordinary benchmark runs do not use it.
`TestStage85BPolicyRuntime` is separately opt-in and requires a no-grant fixture (seed407 by default; STAGE85B_POLICY_SEED can select a fresh disposable workload seed). It verifies deadline termination before a future retry and repository cancellation with real worker processes; it adds no product endpoint.

Stage 8.5B.2C benchmark scenarios add mixed_far (eligible supply about 1.3 km away) and rank51 (fifty closer unauthorized drivers per market, then authorized supply). Use explicit disposable fixtures and separate output files; a GEO-only worker override is required to isolate the rank-51 fallback path. Discovery work counters are included in raw scrapes.

Stage 8.5B.3 readiness contract:

Stage B.3 readiness adds committed arrival/start/completion HTTP routes with a separate driver-lifecycle audience, BUSY GPS tracking and guarded driver reuse. STAGE853_LIFECYCLE=1 extends the existing synthetic harness with bounded setup/lifecycle execution, independent GPS phases, early-offer correlation and simulated pickup/trip delays; dispatch-only mode remains distinct. Profiling is private, bounded and disabled by default. See the lifecycle and profiling runbooks.

The capacity harness (test files only) supports up to 1,000 drivers, 5,000 rides,
600,000 observations and 60 measured minutes within an 85-minute test lifetime.
These are generator limits, not measured production capacity. Setup/command pools
are bounded at 32 workers and GPS requests at 64 slots. The default slot admission
remains immediate; `STAGE853_GPS_SLOT_WAIT=1s` opts into cancellation-safe waiting
bounded by both one second and the next GPS deadline. Misses and schedule slip
remain visible. The SQL observer has its own eight-connection ceiling.

Optional balanced ingress rotates GPS and ride creation across up to four declared
API endpoints and uses another API for lifecycle commands. Distributed fixtures
and moving GPS are explicit alternatives to the colocated static reference.
Metrics include every declared role; pooling refuses incompatible topology,
generator or fixture settings. Current lifecycle results also record each assigned
ride's direct request-to-assignment observation time. Earlier raw files lack that
additive field; analysis reports missing observations explicitly instead of
estimating from percentiles. The capacity runner requires disposable ownership,
fresh output paths and a recorded available-host-memory reserve (default 1 GiB,
user-approved for this campaign). See the performance runbook for exact commands
and the capacity report for passed, failed and unverified workloads.

Stage 8.5C verification adds opt-in bounded API failover cohorts and actual
cross-market movement/grant tests. The cohort controller limits reconnects to
sixteen concurrent attempts and checks old/new location-session ownership.
STAGE85C_LONG_RECOVERY extends only the disposable lifecycle probe to eight
minutes for the unchanged 300-second reconciliation interval; it obtains fresh
test credentials after the external barrier and verifies post-loss reconnect/GPS
while BUSY. These flags and helpers are test code, not production endpoints.
Benchmark scrapes retain process-start metadata. Counter analysis treats missing
or changed lineage as unknown; historical raw files without it remain unchanged.
See the Stage C verification report for executed cases and qualifications.

## Human-Approval Required

No. Operational startup glue; does not own business or financial logic.

## Related ADRs

ADR-0002 (Architecture Style), ADR-0014 (API & Service Communication), ADR-0022 (Observability Strategy), ADR-0024 (Configuration & Environment Strategy).

## Known Issues / Tech Debt

Both roles currently construct the shared dependency graph; only role-owned listeners and loops run. Matching still holds the ride transaction during external discovery.

Stage 9 deployed security tests require an isolated stage9_ database and explicit STAGE9_ALLOW_DISPOSABLE_REDIS_LOSS=1; they exercise real Redis loss after committed suspension. Workload guards require 1 GiB free host RAM, 5 GiB disk, fresh complete VM evidence, and no OOM/sustained swap pressure. Test-only fixtures preserve five-second GPS during ramp-up.
