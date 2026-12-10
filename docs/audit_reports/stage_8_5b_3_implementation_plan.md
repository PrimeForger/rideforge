# Stage 8.5B.3 capacity campaign plan

Date: 2026-12-07; execution update 2026-12-08. Preserve all current uncommitted work and historical evidence;
the capacity source-before manifest records the starting filesystem separately
from HEAD. Readiness results are historical reference, not new capacity passes.

Audit confirms the existing transactional lifecycle, BUSY GPS separation, bounded
generator, request-start cohorts and private profiling. Reference topology remains
two APIs/two workers, pool10/5, two partitions/serial handling, BatchSize1 RequireAll,
100ms relay, ownerless H3 resolution8 and existing bounded discovery/reservation/
matching policies. No production optimization is justified by current evidence.

Use a configurable minimum available-host-memory guard of exactly1073741824bytes
(user approved), record it per execution, and preserve historical2GiB artifacts.
Before every run capture host/Docker CPU, memory, swap, disk and component resource
budgets. Do not compile or run coverage alongside timed measurements. Stop/drain
on guard, unsafe paging, OOM or unreliable scheduling; preserve partial results.

First run a short100-driver reference, then250 drivers/50GPS per second/25rides
per minute for a five-minute screening probe; evaluate correctness, achieved load,
latency, resource trend and headroom before500. Separate screening from30-minute
sustained and60-minute endurance claims. Existing generator caps500drivers/2000rides
and25-minute total lifetime must be inspected before longer/larger experiments;
do not bypass limits or call short probes sustainable capacity certification.

Reuse the existing runner/analyzer, adding explicit bounded capacity parameters
and configurable guards. Keep synthetic accelerated pickup1s/trip6s/accept100ms,
five-second staggered GPS and two markets fixed for the first comparisons.
Per-market feasibility is checked before execution. Report assignment concentration
rather than modifying ranking to distribute assignments.

When resources permit, separately run realistic occupancy, GPS-only, sparse/mixed
authorization, burst/exhaustion, loaded profiling, process/dependency recovery and
API replica comparisons. Two partitions cap active consumers at two; more workers
also add relays/reconciliation/connections. Do not change partition or serial
processing semantics to manufacture worker scaling. Significant redesign remains
out of scope. Preserve authoritative SQL/grants/generations/demand/outbox invariants.

Run relevant current-source required-service tests and Linux races after principal
measurements, with explicit skips and command results. Check scripts/Compose/diff;
no schema/SQL/workflow change is planned. Record environment-gated experiments
honestly, research official current regional pricing or expose pending inputs,
and deliver verification/cost reports plus runbook/status/session updates.
No paid provisioning or Stage8.5C acceptance is authorized.

## Execution amendments supported by observed limits

The first 500-driver screen missed GPS slot admissions with 16 slots; a bounded
32-slot repeat passed. The first 30-minute run filled the eight-worker command
queue and missed 46 planned requests. Increasing only generator command/GPS
workers to 16/64 passed 1,500 rides over 30 measured minutes. At 1,000 drivers,
the first 30-minute run completed 3,000 rides but missed 62 GPS slot admissions.
An explicit one-second, cadence-bounded slot wait was added test-first; defaults
remain unchanged. Its subsequent clean 30-minute run recorded zero actual waits,
so the result cannot establish that waiting caused the improvement. Failed runs
remain failed. No application saturation or production optimization was inferred.

Current generator bounds are 1,000 drivers, 5,000 rides, 60 measured minutes,
600,000 observations and an 85-minute test lifetime. These supersede the earlier
readiness limits cited in this plan, while retaining bounded queues and strict
miss accounting. The SQL observer is capped at eight connections.

Horizontal comparisons use equivalent five-minute 1,000-driver/500-ride workloads
with explicitly balanced ingress. Additional replicas reuse the reference images;
the topic retains two partitions. Distributed/moving GPS, realistic occupancy,
sparse/mixed authorization, burst/exhaustion and process/dependency recovery are
separate diagnostics. Full required-service coverage, vet and Linux races follow
timed work. No numerical production/cloud capacity is approved by these amendments.

Final review also adds direct per-ride request-to-assignment observation (older
files remain missing that total), rejects stale telemetry after 30 seconds and
censors counter intervals across process restart. Their failing fixtures were
reproduced before correction. The separate clean 50-ride check and representative
recovery exercised these changes. Full native coverage and the corrected full
Linux dependency-backed race run each passed 374 tests/subtests, with nine explicit
skips. The initial Linux address-guard failure remains retained. Whole-tree
formatting drift in 30 unchanged pre-existing files is outside this campaign.
The final verification report and evidence manifest define the accepted bounded
scope; this plan does not certify every workload in the original matrix.
