# Stage 8 final architectural acceptance

Date: 2026-12-09. **Stage 8.5C is COMPLETE ? LOCALLY VERIFIED for the declared representative scope. The local distributed-architecture roadmap can close with the qualifications below.** The current acceptance boundary is synthetic local engineering verification. The [verification report](stage_8_5c_verification_report.md) is the source of executed test results, and the [operational report](stage_8_operational_readiness_report.md) separates retention/backup proposals from implemented capabilities.

## Separate acceptance decisions

| Acceptance area | Established evidence | Remaining boundary | Current decision |
| --- | --- | --- | --- |
| Local distributed architecture | PostgreSQL authority, generation/assignment fencing, durable outbox/Kafka processing, independent processes, connected recovery/session corrections and executed failure cases | Full-loss Redis, operational drills, native and Linux race gates passed; failed/partial diagnostic workloads remain qualified | Accepted for declared local scope |
| Local capacity | Historical B.3: 1,000 drivers/about 200 GPS per second/100 arrival-cohort completions per minute for 30 minutes; current corrected Stage C: 500 drivers/about 100 GPS per second/50 arrivals per minute for 60 minutes | No current 1,000-driver rerun, saturation bound or commercial demand distribution; realistic longer occupancy separate | Bounded synthetic evidence only |
| Production security | Existing authenticated driver sockets/lifecycle scopes and session/sequence fencing; source review found no Stage C production blocker | Trusted issuer, production credentials/secrets/access and complete rider/driver command authorization/threat review remain unverified or unimplemented | NOT ACCEPTED for production |
| Production operations | Local failure runbook, logical restore smoke, growth/retention audit and guarded diagnostics | Single-node dependencies; no PITR/off-host backup/HA/RPO/RTO/on-call certification or approved data-retention schedule | NOT ACCEPTED for production |
| Cloud/infrastructure | Earlier public-input cost models and local replica screens | No verified provider deployment/capacity, regional redundancy, purchase or procurement approval | UNVERIFIED/MODELED |
| Commercial launch | Synthetic geography and provisional persisted matching policy | Production market/data approval, rider cancellation/notification, mobile/background push, trusted identity, payments/refunds and business support remain separate requirements | NOT READY |

## Architecture capabilities

| Capability | Verified scope | Remaining limitation | Verdict |
| --- | --- | --- | --- |
| PostgreSQL ride/driver/offer/assignment authority | Existing regional/uniqueness/generation/lifecycle regressions plus new executed fault readbacks | Tested boundaries are not a formal proof of all histories; application dependency-direction debt remains documented | Retained in executed cases |
| At-least-once outbox and Kafka | Token-fenced leases, aggregate order, transaction markers, real crash replay and broker restoration | Late transport duplicates remain possible; future aggregate heads delay later rows; DLQ requires investigation/replay operations | Retained with qualifications |
| Advisory reservation | Existing ownership UUID compare/delete, real TTL crash tests and stale-owner fencing | Redis loss removes coordination, not PostgreSQL uniqueness | Retained |
| Connected offer delivery | Lost-route reproduction corrected with bounded authoritative page sweep; actual receipt before subscriber restoration | Queue/scan/expiry bounds; no exactly-once transport or mobile/background guarantee | Adequate for executed connected fixture |
| Socket/location ownership | Atomic predecessor-fenced registration, bounded local install, actual failover cohorts and stale GPS rejection | Compatible API rollout is required; lost Redis evidence requires fresh client registration/GPS | Retained in executed scope |
| Geography | H3/GEO discovery, PostGIS containment, route support, driver grants and transactional authority remain separate; actual two-market movement/grant test passed | Bounded spatial recall, reviewed synthetic geography only; no region-specific matching branch or cell owner | Boundaries preserved |
| Recovery | Worker/broker/Redis/PG interruption diagnostics, physical COMMIT response loss, authenticated client resumption after PG fault | Service readiness is not consumer progress or device receipt; full-loss and operational gates passed; not every instruction-level failure is covered | Verified representative scope |
| Sustained behavior | Independent full 60-minute corrected-runtime run completed 3,000/3,000 rides | Whole-hour reset-safe counter totals censored; one-hour heap stability is not indefinite leak freedom | Endurance latency/lifecycle gate passed with measurement qualifications |

## Current answers

Stage C is locally complete for its declared representative architecture scope. Local roadmap closure does not grant production, security, cloud or commercial acceptance. The new connected recovery is adequate within its measured small pending-offer scope and bounded API cohorts; it is not an unconditional delivery guarantee. PostgreSQL remains authoritative and no production reservation, geographic ownership or matching protocol was redesigned.

Isolated broker and overlapping failures showed new consumer membership and useful dispatch around 30 seconds after restoration; old Stable membership briefly survived before rebalancing. This identifies the dominant observed delay in those runs. The precise historical 51.726-second result remains unattributed at component granularity. Existing 30-second group timing, publication timeout/backoff, claim leases and client/business retry windows remain explicit operational waits. None was shortened to obtain a favorable test result.

The 60-minute run passed its 500-driver/3,000-ride direct latency and lifecycle workload. Highest historical verified local population remains 1,000 in B.3; current Stage C reconfirmed 500 for an hour. Application saturation and cloud capacity remain unknown. The conservative local planning envelope is not a production launch limit.

Before production deployment, retain the verified local gates and establish compatible rollout, trusted identity/access, production secret handling, monitored off-host backups/PITR/restore objectives, dependency availability, operational ownership and approved replay/retention policy. Before public commercial launch, additionally approve real markets/geographic data, rider experience/cancellation/notification, mobile delivery, payments/refunds and realistic demand/failure reserve. These are separate acceptance decisions; no paid deployment or business feature is authorized by this report.

Final evidence: native and Linux required-service suites each passed 397 test/subtest checks with zero failures and 11 explicit skips; separate runtime/phased cases are identified in the verification report. The 100-moving-driver longer-trip diagnostic completed 45/45 rides. Actual API death during a blocked completion preserved state and cross-API replay produced one completion. A RAM-guard-stopped worker-restart workload remains partial; Redis/PG fault workloads retain their errors and delivery limits. Whole-hour counter totals, exact historical 51.726-second decomposition, remote CI and production readiness remain unverified. No blanket zero-DLQ or global 80% coverage claim is made.
