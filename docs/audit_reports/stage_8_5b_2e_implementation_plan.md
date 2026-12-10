# Stage 8.5B.2E execution plan

Date: 2026-12-07. Defined before new performance results. Execution completed; see the separate verification report for actual outcomes and qualifications.

## Fixed implementation and environment

Current branch staging, revision4e2e0e857086454917d6964bc659fd4a8fd4a199,
with the existing uncommitted B.1–B.2D work preserved in a SHA256 manifest.
Confirm accepted fixes by source/test inspection rather than duplicating previous
audits. Use a dedicated `rideforge-acceptance` disposable project: two APIs/two
workers, PostGIS15/3.5, Redis7.4.4, Redpanda24.3.10, migrations1–8. Preserve
pool10/5, two partitions, synchronous BatchSize1/RequireAll,100 ms polling,
H3res8, finite discovery limits200 raw/800 transfers/150 cell operations/four GEO
rounds/two seconds, reservationTTL20s, persisted5 attempts/10s retry/120s deadline
and all normal background schedules. No production optimization is planned.

## Essential benchmark measurement corrections

Existing independent GPS attempt/completion counter subtraction can yield more
successes than attempts across a measurement boundary; stopGPS cancels in-flight
HTTP calls, contaminating final GPS failure counts. Use a bounded request-start
cohort with actual completion/status/latency, stop scheduling and drain bounded
requests, and collect setup/session/ACK/acceptance timing. Add meaningful cohort,
concurrency and capacity tests before integrating it. Keep the existing ONLINE-only
GPS workload behavior: assigned drivers leave active GPS because the application
currently rejects BUSY-driver location writes. Report achieved rates explicitly.
Move Prometheus start scraping after warm-up; raw HTTP cohorts and asynchronous
counter boundaries remain separately identified. Compile the normal non-race Go
test executable once before performance runs. No compilers or correctness/race
suites during timed workloads. No driver recycling or forced completion.

## Predeclared workload matrix

All principal runs use fresh disposable volumes, two synthetic markets, identical
coordinates (seed modulo100=1), ten-second warm-up and five-second GPS cadence.
Each connected driver is used at most once for an authoritative assignment.

| Workload | Repetitions / seeds | Drivers | Rides/min / rides | Measured window |
| --- | --- | ---: | --- | --- |
| Idle | One fresh empty stack |0|0 /0|60s after readiness |
| Small dense |3:2001,2101,2201|50|5 /10|120s each |
| Moderate dense |3:2301,2401,2501|100|10 /20|120s each |
| Optional launch-oriented |1:2601|500|50 /100|120s |
| Background-cycle diagnostic |1:2701|50|2 /11|330s |

Execution note: the seed2001 application run passed10/10 and1064/1064 GPS, but
PowerShell returned a null sampler ExitCode and the wrapper stopped. Preserve
that initial diagnostic and repeat the same workload as seed3001 (same coordinates,
rates, duration and configuration) after adding an explicit sampler-completion
record. This corrects orchestration evidence, not application settings or target
selection; the original measurements remain visible and are not pooled.

The diagnostic spans the normal300-second H3/demand reconciliation cycle; it is
not pooled with principal runs. The500-driver attempt follows the100-driver runs
only if generator/host remain reliable: no missed ride scheduling, at most1% GPS
transport/timeouts, no sustained hostCPU above85%, at least2 GiB host memory
available, and no evidence the generator cannot schedule within one GPS interval.
Stop escalation on unreliable resources; inability to run500 is not application
capacity evidence. Serial setup must fit the existing bounded test deadline.

Separate correctness workloads use sparse and mixed_far supply, GEO-only rank51,
stable-group queued overlapping rides, two markets, and no authorized supply.
GEO-only worker configuration is temporary and restored. Recovery probes reuse
existing readiness barriers/subprocess tests: committed retry plus actual worker
kill/restart; real broker interruption/recovery; real Redis interruption/recovery;
authenticated cross-API reconnect and pending-offer recovery. Record misses of a
fault window as diagnostics, never successful fault-injection evidence.

## Measurement and acceptance

Retain raw request observations, source/image/environment identity, scheduling
slip, offered/achieved rates, outcomes and sampled resources. Benchmark-side
sampling targets five seconds, with actual sample timestamps/duration recorded;
sequential Docker/SQL sampling can extend that interval. Collect per-role Go/process
metrics, Docker CPU/memory, generator CPU/memory, PostgreSQL connections/locks/
database/table activity and row growth, Redis INFO counters/network/keys, and
Kafka lag/partition offsets. No new monitoring platform or public pprof endpoint.
Label sampled peaks, snapshots and missing measurements. Inspect current query
profiling availability rather than enabling extensions for this verification.

Use raw per-request p50/p95; omit p99. Pool only equivalent principal trials
within each driver level. Historical runs retain their original small samples,
different durations/warm-up and old GPS bookkeeping; compare them descriptively,
not as causal or interchangeable observations. Exact matching-only transaction
p95 is unavailable; distinguish handler/generic transaction proxies and existing
component lock observations. Never sum component percentiles.

Correctness is mandatory: no unauthorized/conflicting assignment, stale work,
extra attempt, premature retry, normal-no-supply DLQ or tested durable loss.
Assess the user's provisional targets: offerp95<1s, HTTPp95<300ms, acceptedGPSp95
<50ms, matchingp95<300ms, committed assignmentp95<2s, publicationp95<50ms,
eligible outbox waitp95<100ms. A missed target is reported and investigated before
any unconditional acceptance; minor percentile noise does not authorize retuning.

Run new required-service PostgreSQL/Redis/Kafka suites, full native coverage/vet,
full dependency-backed Linux races, explicit four-process/geographic/policy
regressions, Compose and diff checks. SQL/migration/workflow gates apply only if
those surfaces change. Skips and historical results are not new passes.

## Closure and readiness

Deliver consolidated verification/raw artifacts and Stage8.5B.3 readiness report;
update status, relevant benchmark/package/architecture docs and session history.
Audit exact completion/arrival/start/availability/event behavior, generator bounds,
profiling and scaling constraints. Classify prerequisites for sustained capacity,
Stage8 acceptance, public launch and future scaling. Do not implement the missing
lifecycle, authentication, push, profiling platform or Stage8.5B.3 itself.
Cleanup only the dedicated project's resources and task-specific private runtime
environment, preserving other projects and historical artifacts.
