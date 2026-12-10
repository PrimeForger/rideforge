# Stage 8.5B.3 readiness verdict

Date: 2026-12-07. This updates the earlier B.2E readiness audit, preserved byte for
byte in [the prior snapshot](stage_8_5b_3_readiness_prior_8_5b_2e_snapshot.md).
Full evidence, commands, workload/performance tables, failures and deployment
requirements are in [the verification report](stage_8_5b_3_readiness_verification_report.md).

**Lifecycle software is implemented and locally verified. Overall sustained
readiness acceptance remains OPEN / ENVIRONMENT-GATED.** Stage 8.5B.3 capacity
certification has not begun. The user explicitly chose to keep guarded workloads
unverified on this host after the available-memory guard interrupted them.

| Prerequisite | Status | Actual evidence | Remaining action | Blocks B.3? |
| --- | --- | --- | --- | --- |
| Authoritative arrival/start/completion | Locally verified | Authenticated HTTP, real PostgreSQL rollback/replay/concurrency, two API/two worker regressions | Remote CI and release review | No software blocker for tested scope |
| Assignment ownership and safe reuse | Locally verified | One driver reached eight completed rides; partial workload two drivers seven each; old completion cannot change a new assignment | Broader sustained workload validation | Not for bounded functional tests |
| Active-trip GPS and supply separation | Locally verified | BUSY packets accepted, GEO/H3/online exclusion, cross-API session replacement and sequence fencing | Broader operational failure testing | Not for tested paths |
| Generator | Implemented; unit/integration verified; sustained configuration unverified | Bounded setup/commands/GPS, early correlation, cohorts, per-market authorized feasibility, stop/drain, post-completion pause and censored eligibility | Complete final 50/100-driver guarded 600s runs on suitable host | Yes for sustained acceptance |
| Secure profiling | Prepared and privately verified | Six pprof types, public routes404, excessive CPU duration400; pg_stat_statements top20 categories | Loaded hot-path profiles; idle CPU capture had no samples | Yes for cost/saturation attribution |
| Host headroom | Unsuitable for guarded acceptance | Available memory fell below2GiB; partial50-driver interval160.019s,14 completed | Stable isolated environment retaining all resource guards | Yes |
| Sustained readiness matrix | Unverified | Smoke and50-driver diagnostic interrupted;100/500 not attempted | Run exact declared workloads and retain client cohorts/resource data | Yes |
| Production readiness | Not certified | Synthetic markets/local single-broker topology only | Trusted token issuer, broader HTTP authorization, reviewed real markets, push, operational recovery and remote CI | Separate launch gates |

The unsafe driver-only completion shortcut has been removed. Ride-scoped
completion commits terminal ride state, appropriate driver status revision and
outbox events atomically; PostgreSQL remains authoritative. OFFLINE intent is
preserved. Derived ONLINE status is insufficient for reuse until a valid current
GPS packet establishes freshness. BUSY tracking retains session/sequence rules
without becoming available supply. Redis projections can lag authoritative state;
existing PostgreSQL authorization and assignment uniqueness remain the final guard.

No migration, producer/outbox polling optimization, discovery/ranking redesign,
matching transaction restructuring or capacity tuning was introduced. Migrations
remain000001 through000008. The geographical discovery/resolution/serviceability/driver
authorization/transaction boundaries remain separate and matching stays generic.

Implementation readiness, generator readiness, profiling readiness, environment
readiness and production readiness are different conclusions. The mandatory
sustained-workload gate is not passed. Capacity certification may begin only after
that gate and loaded profiling/environment prerequisites are satisfied; current
host diagnostics cannot certify throughput, latency SLAs or a production sizing.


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
