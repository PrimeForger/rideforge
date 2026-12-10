# Stage 8.5B.3 readiness verdict

See [the detailed verification report](stage_8_5b_3_readiness_verification_report.md) and [the earlier environment-gated snapshot](stage_8_5b_3_readiness_before_successful_retry.md).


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
