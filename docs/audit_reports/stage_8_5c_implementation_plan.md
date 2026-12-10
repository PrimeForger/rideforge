# Stage 8.5C execution plan

Date: 2026-12-09 (Asia/Calcutta). Status: executed; see the verification report for passes, failed/partial diagnostics and qualifications. Historical passes
are references, not new results. `stage_8_5c_source_before.json` records the dirty
staging worktree at HEAD4e2e0e857086454917d6964bc659fd4a8fd4a199 before changes.

## Architecture and safety

Retain two independent APIs/two workers, pool10/5, two partitions/serial handlers,
BatchSize1/RequireAll,100ms relay, H3res8 and current discovery bounds, reservation
TTL20s and persisted five-attempt/10s/120s matching policy. PostgreSQL owns business
decisions. Redis proximity, PostGIS containment, serviceability, driver grants and
transactional assignment remain separate. No geographic ownership or new scheduler.

Reuse only the explicitly owned `rideforge-readiness` disposable project and its
synthetic credentials/markets. Verify ownership before destructive commands. Other
projects are excluded. Use fresh Stage C artifact paths and preserve previous data.
Record process/image/binary identities. The1GiB available-host-RAM reserve,5GiB
disk floor, OOM/swap/sampler checks and30second telemetry freshness remain enforced.
Stop new schedules/drain on guard failure. Missing telemetry is not success.
Do not compile, cover or race-test during principal timed/endurance measurements.

## Predeclared fault matrix

| Family | Scenarios | Evidence and required outcome |
| --- | --- | --- |
|Isolated recovery attribution|One worker killed; one restarted; both paused; broker,Redis,PG separately interrupted; bounded response delays; then overlap|UTC timeline,ready/group/offset/claim/dispatch boundaries,final SQL; attribute mechanisms only from evidence|
|API/session recovery|Actual API death with live sockets; replacement API;50/100/250/500 reconnect cohorts with jitter and synchronized bounded bursts|Current registry ownership,old-session rejection,fresh sequence acceptance,pending-offer restoration,BUSY exclusion,auth/session/queue/latency counts|
|Connected offers|Suppress committed route; subscriber gap; queue pressure;duplicates;expired/stale generation;session replacement|Actual valid PostgreSQL offer and existing open socket; reproduce before correction; no duplicate business effect or claim of exactly-once delivery|
|Worker boundaries|Before/during match;reservation-before-commit;commit-before-offset;outbox claim/ack-before-finalize;no-supply/retry/deadline|Deterministic barriers or existing subprocess tests; distinguish actual kills from simulated errors;fencing,markers,attempts and reservations safe|
|Kafka/outbox|Broker before/after creation/during lifecycle;backlog recovery;DLQ failure;replay;future retry ahead of terminal event|Durable state/rows and offsets; no false publication or handled-offset acknowledgement; cancellation authority distinct from notification|
|Redis|Existing persistence;empty derived store;outage matching/trip/startup;restoration with/without worker restart;concurrent rebuild/new GPS|Run exact previously skipped phased tests;lost sessions require new activity;no historical-coordinate freshness,BUSY supply or resurrected terminal demand|
|PostgreSQL|Creation/matching/acceptance/lifecycle/finalization/reconciliation interruption;running-pool recovery;restart|Safe errors,no fabricated success or partial lifecycle,atomic events,state and generation readbacks|
|Uncertain commit|Confirmed rollback/server rejection;lost commit acknowledgement;replay|Use existing simulated boundary and,if feasible,a bounded disposable protocol proxy;label physical vs simulated;never destructively clean unknown commit|
|Movement/lifecycle|Two markets;cell/area movement;grant/route changes;stale indexes;duplicate/delayed commands and events|Authoritative grants/assignments/generations,versioned projections,sessions and reservations remain fenced|
|Operational|Startup dependency order/invalid config;graceful and forced shutdown;logical restore smoke|Bounded exit/readiness,recoverable work,restored invariant readback;no HA/PITR/RPO certification|

## Acceptance and measurement budgets

Healthy objectives:offerp95<1s,p99<2s;creationp95<300ms;GPSp95<50ms;
matchingp95<300ms;direct request-to-assignment observationp95<2s. These are local
engineering objectives, not SLAs. Failures require zero unauthorized/conflicting
assignments,stale accepted sessions,extra effective lifecycle events,incorrect
attempts,premature retries or normal-no-supply DLQ. Terminal unsuccessful outcomes
at the actual deadline during outage may be correct and must be examined.

Predeclare short isolated outages of approximately5seconds where applicable.
After dependency health returns: readiness budget20s; first useful dispatch budget
75s and backlog budget90s for bounded diagnostic loads (baseline classification,
not a rider promise). Dispatch over15s requires timeline investigation; lowering
timeouts/leases requires demonstrated cause and safe in-flight/fencing analysis.
Connected valid-offer recovery objective is5s in the declared small fixture;
larger pending sets must report actual sweep/expiration limitations. Reconnection
cohort budget45s with p95<10s and at most16concurrent attempts; synchronized burst
means simultaneous scheduled demand, not unbounded500parallel dials. Redis status/
demand reconstruction budget30s after explicit worker startup, or the configured
periodic reconciliation interval when workers stay running. Fresh supply additionally
requires valid new session/GPS. Refuse additional fault injection during unsafe
headroom. A failed budget remains failed, even when correctness eventually recovers.

Record fault/detection/restoration/readiness/group assignment/first event/claim/
acknowledgement/match/offer/assignment/backlog boundaries where observable. Sampling
gaps and proxy ages are labeled. Censor counters across process restart. Do not
add unrelated percentiles or infer delivery from a successful socket write.

## Corrections and endurance

Only reproduced defects justify runtime changes. Start with connected-delivery
reproduction; inspect socket registration concurrency and retained-state recovery.
Prefer existing authoritative offer readers,local socket ownership and bounded
shared recovery work; no new service/table/framework or query on every GPS update.
Any correction gets failing regression evidence,focused tests,actual rerun,README
and deployment/rollback notes. Repository SQL stays in queries/sqlc; application
code depends on ports. Retain architectural transaction exceptions already recorded.

After necessary corrections and short validation, run500drivers,3000rides,50/min,
5sGPS,two markets,60measured minutes,comparable accelerated timings. Expected
360000GPS + about15000lifecycle requests +setup/drain fit600000observations;
verify actual record paths and85minute lifetime before starting. Keep command16/
GPS64 bounds and explicit slot policy. Compare early/middle/late resources,table/
index/WAL/topic growth and direct correlated latency. A guard stop is partial and
cannot close the endurance requirement. Longer realistic BUSY diagnostic is separate.

## Final gates and deliverables

Run targeted and full native required-service coverage,vet/default+integration,
full Linux required-service races,exact phased Redis tests,actual deployed and
policy/geography/lifecycle/fault cases. Linux Redis uses the safety-approved host
alias when required. Report each skip and failed rerun. Changed Go must be formatted;
preserve existing unrelated formatting drift. Validate scripts,Compose and diff;
run pinned sqlc/drift and migrations/workflow checks only where changes require them.
Inspect CI configuration; do not push/dispatch or claim remote CI execution.

Deliver audit,verification,operational-readiness and final Stage8acceptance reports,
raw timestamps/readbacks/resources/hash manifests,updated current docs/runbooks/
READMEs and session record. Propose retention aligned with replay and backup horizons;
implement no arbitrary deletion. Logical restore is not production PITR or HA.
No paid/cloud deployment,larger-capacity chase,identity-provider/mobile-push/payment
implementation or commercial-launch certification is included. Mandatory open gates
retain a PARTIAL/ENVIRONMENT-GATED verdict; completion is evidence-dependent.
