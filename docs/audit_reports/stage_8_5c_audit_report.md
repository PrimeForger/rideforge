# Stage 8.5C architecture and failure audit

Date:2026-12-09. Audit in progress; entries distinguish source inspection from new
execution. Starting provenance is `stage_8_5c_source_before.json` (1113files,
639dirty worktree entries). Existing work and historical artifacts are preserved.

## Confirmed execution paths

* `cmd/api/main.go`: role-owned listeners/workers,shared cancellation,readiness
  dependency checks and bounded shutdown. Kafka consumer failure exits the worker;
  Compose restart policy supplies process restart. Readiness is not group assignment.
* `kafka/consumer.go`: default kafka-go ReaderConfig except brokers/topic/group;
  synchronous handler,processed business transactions before source commit;bounded
  retries then acknowledged DLQ before offset commit. Library group timing must be
  verified against the pinned source and isolated runtime evidence.
* `outbox/worker.go`:100ms polling,50claims/pass,10s publication context,2s error
  polling and bounded exponential retry. Claim/finalization are short PG operations;
  a crash/uncertain acknowledgement preserves at-least-once replay limitations.
* `postgres/tx.go` and event router: commit errors retain unknown-outcome identity;
  transactional processed markers/generation prevent effective duplicate business
  actions; confirmed rollback cleanup differs from unknown commit cleanup.
* `matching_engine.go`: ride generation claim precedes bounded external discovery
  while retaining the transaction; route/grant checks and authoritative insertion
  remain independent of advisory Redis reservation. No-supply handling is durable.
* `ride_lifecycle.go`: ride->driver->outbox locking,atomic completion and availability
  revision; old completion no-ops before touching a newer assignment;Redis not needed
  for the durable transition.
* `realtime/client.go`: eligible offers are recovered once in Start after session
  registration; writePump revalidates current registry and PG eligibility before
  writing; client ACK records delivery,not acceptance. There is no connected-socket
  pending-offer recovery loop. This confirms a source-path gap,not yet a runtime
  reproduction. New delivery work must preserve ACK/session/deadline fencing.
* `offer_route_subscriber.go`:16workers,256queue;queue overflow drops routing work;
  resubscribe confirms readiness but does not scan missed pending offers.
* `driver_session_registry.go`: compare/refresh/delete fence owners; socket and
  location registration currently occur as separate SET operations. Concurrent
  registration interleaving requires a deterministic test before any correction.
* `location/h3_recovery_service.go`: bounded PG status pages plus exact Redis accepted
  location/session/sequence snapshot checks. Empty Redis cannot turn historical PG
  coordinates into fresh supply. Demand has separate version-fenced reconciliation.

## Mandatory gaps and retained limits

Previously unexecuted exact tests are `TestStage83CRedisRestartPhased` (prepare/
verify processes around empty-state restart) and `TestLocationAfterActualRedisRestart`
(explicit owned restart-container flag). `TestStage83CWorkerChild` is the child of
the actual subprocess recovery test; invoke/record its parent rather than counting
the bulk-suite skip as a pass. Other opt-in runtime tests require separate execution.

B.3's combined worker/broker51.726s p95 does not prove a cause. Stage C must isolate
faults and group/lease/retry/dispatch boundaries. Complete Redis loss,PostgreSQL
interruption,fleet reconnection,connected-offer loss,60minute endurance and restore
smoke are new work,not inherited passes. Late outbox duplicates,non-atomic Redis
side effects,finite spatial recall,untrusted production issuer/mobile integration,
single-node dependencies and remote CI remain explicit boundaries.

No new test has passed merely because this audit lists its code path. Runtime
reproductions,chosen corrections and exact evidence will be added as executed.

## Confirmed reproductions and narrow corrections

The earlier execution-path notes above describe the pre-change snapshot, not the
current implementation. Stage C subsequently reproduced four defects:

| Defect | Reproduction | Correction and evidence |
| --- | --- | --- |
| Connected socket misses an absent Pub/Sub route | Separate API process/real PG+Redis: valid offer remained eligible after a five-second socket timeout | One API-local bounded authoritative page sweep, existing queue/workers, session/generation/deadline revalidation; focused recovery about 1.0 s |
| Queued offer validation ignores caller cancellation | Real socket/Redis plus blocking reader continued after caller cancellation | Carry caller context through queue and bound validation/write; deterministic cancellation regression passed |
| Socket and location registrations tear | Pause A after route mutation, fully register B, resume A: route B/location A | Atomic registration of the two existing keys, immutable predecessor CAS; real Redis interleaving and stale command replay passed |
| Older local installation replaces newer connection | Pause A welcome, fully install B, resume A: older hub client displaced B | Bounded local registration gate covers Redis and hub install before welcome, with identity-fenced cleanup; deterministic interleaving passed |

The production correction does not alter matching, reservation ownership, driver
assignment uniqueness, region grants, geographic search, policy persistence, outbox
polling/claims or Kafka retry settings. Pinned sqlc generation added the bounded
eligible-offer page query without a schema migration. Full-pipeline route-loss
suppression also passed: subscriptions were disabled and current Pub/Sub clients
closed on owned disposable Redis while the authenticated driver socket stayed
open; a real HTTP-created/Kafka-matched offer arrived in about 519 ms before
subscriptions returned. Reconnect and PostgreSQL acceptance then passed. The first
combined regression's delivery succeeded but its subsequent reconnect reached the
intentionally unready API before subscription restoration; that failure is retained.

The first correction snapshot passed 385 native and 385 dependency-backed Linux
race test/subtest checks, with zero failures and ten explicit opt-in/helper skips.
The exact phased and actual Redis-restart tests were also run separately with the
required integration tag and passed. Initial no-test, malformed, overlapping and
cache-ACL attempts are excluded from pass counts. Later test-strengthening and
additional process/failure cases remain subject to their own final reruns.

## Architectural boundary review

Domain packages remain free of I/O/framework imports. Stage C adds no application
SQL or infrastructure dependency. SQL stays in queries/ and generated sqlc files;
repositories retain transaction selection and mapping. The new paging contract
extends the existing offer reader rather than introducing another persistence or
scheduling service. Bootstrap still owns independent API/worker composition.

Current source has existing architectural debt: application code imports concrete
Redis/session types and observability adapters; transaction ports expose sql.Tx.
This is an exception to strict ports-only dependency direction, not a new Stage C
boundary or proof of a fully infrastructure-independent application layer. The
current HTTP adapter uses net/http and Gorilla WebSocket; the reliability audit
follows actual source rather than assuming a framework from historical briefs.

Geographic discovery remains H3/GEO; PostGIS resolves configured boundaries;
service-area and driver-grant policies remain distinct; PostgreSQL transactions
recheck offer/assignment authority. No market branch, cell owner, process-local
assignment authority or separate geographic policy engine was added. Existing
regional revocation, acceptance, lifecycle, generation and reconciliation tests
were exercised in the first full required-service runs. Additional deployed
movement/failure cases and the final readiness verdict require their explicit
execution evidence.

## Cancellation delivery contract inspection

`TestDelayedRetryDoesNotBlockAuthoritativeCancellation` inserts a placeholder
`ride.cancelled` row in a temporary relay table. It proves immediate durable
cancellation and same-aggregate ordering; it is not an application notification
contract. Current HTTP routes expose no cancellation command and EventRouter's
allowlist does not support `ride.cancelled`. The deployed policy fixture explicitly
uses a repository transaction and does not publish that placeholder. Consequently
actual rider cancellation notification latency cannot be claimed from these
fixtures. Stage C strengthens the component measurement of the ten-second head's
claim-eligibility delay, retaining aggregate order. Adding a public cancellation
workflow would be a separate lifecycle/product integration, not a safe inference
from this audit. Authoritative status prevents later matching and offer eligibility;
end-to-end notification remains an explicit launch limitation.
