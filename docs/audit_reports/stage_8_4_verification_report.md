# Stage 8.4 verification report

**Date:** 2026-11-22. **Environment:** disposable local Docker Compose, Windows host, Go 1.25.3, two real API containers, two real worker containers, one PostGIS 15, one Redis 7.4.4, one Redpanda 24.3.10. No production data or deployment was touched.

The disposable containers and network were stopped after verification with `docker compose down`; named database and broker volumes were retained.

## Audit and implementation

The prior `cmd/api` process started HTTP/WebSocket, Kafka consumption, outbox, expiration, and reconciliation together. PostgreSQL's application pool was unbounded, and no role readiness probes existed. The new `RIDEFORGE_ROLE=api|worker` runs only role-owned listeners and loops. APIs own sockets, Redis offer-route subscriptions, and surge refresh; workers own Kafka, matching, outbox, offer expiration, heartbeat recovery, H3/GEO reconciliation, and demand reconciliation. Each worker can process any H3 cell. PostgreSQL claims, conditional updates, processed-event IDs, and Redis version/session fences protect overlapping workers. No singleton scheduler or geographic owner was introduced. The full audit answers and component inventory are in [the implementation plan](stage_8_4_implementation_plan.md).

Both roles currently construct a shared dependency graph. The worker starts no client-facing HTTP or WebSocket listener; only a lightweight probe listener. Worker offers cross Redis Pub/Sub to the API owning the socket, and reconnect recovery reads PostgreSQL. Redis route subscriber shutdown now closes its blocked receive. The API's local WebSockets are closed on SIGTERM. Critical loop exits are supervised; unrecoverable Kafka consumer exits fail the process. PostgreSQL, Redis, and Kafka clients are closed after loop shutdown.

The default database pool is 10 open and 5 idle connections per process, with 30-minute maximum lifetime and 5-minute idle lifetime. Four app replicas therefore allow at most 40 application connections; plan another 5–10 for migrations and administration. The local low-load snapshot showed 11 idle application connections and one active administrative connection. No PgBouncer or separate infrastructure was added.

## Concrete blockers found during end-to-end verification

1. Adaptive ring search reset its remaining ring/cell budget every time it selected a profile. A no-driver ride kept a PostgreSQL transaction open and generated more than **3.6 million Redis SSCANs**. Preserving consumed budget and terminating at the selected maximum ring fixed the loop. A regression test failed before the fix and passed after it.
2. `RideRepository` wrote `uuid.Nil` into `rides.driver_id`, while authoritative offer delivery requires SQL `NULL` for an unassigned ride. A live integration test reproduced the mismatch. Repository insert/update now map the zero UUID to SQL `NULL`; the full offer flow then passed.
3. The actual WebSocket route lacked the leading slash. `/ws/driver` returned 404 until route registration was corrected.
4. API SIGTERM with a pending WebSocket offer originally reached the 15-second shutdown deadline and exited 1. Closing the Redis Pub/Sub receive from the lifecycle supervisor reduced the observed stop to 0.95 seconds with exit 0; the pending offer still recovered on another API.
5. Two heartbeat workers could both read an ONLINE driver and both apply offline side effects. A conditional PostgreSQL ONLINE→OFFLINE update now makes only one worker emit the event and revision. A live concurrent integration test covers this and preserves BUSY drivers.

## Real multi-process results

| Scenario | Observation |
| --- | --- |
| Normal 2 API / 2 worker flow | Both APIs served requests and both workers joined `matching-group`, one assigned to each of two fresh local `ride.events` partitions. API 1 accepted online/location/ride commands; API 2 received the offer over WebSocket after worker matching and outbox publication. ACK and acceptance reached PostgreSQL, with one authoritative driver assignment. |
| Cross-API reconnect | Closing the API 2 socket and connecting to API 1 changed both instance and session IDs. API 1 recovered the same unexpired PostgreSQL offer. The old location session was rejected with HTTP 409; the new Redis session owner matched API 1. |
| API process termination | With an eligible offer on API 2, SIGTERM stopped that container cleanly in 0.95 seconds. The driver reconnected to API 1, recovered the offer, and accepted the ride. No duplicate authoritative offer or assignment was observed in that test. |
| Worker termination | Worker 1 stopped in 1.26 seconds. Worker 2 stayed ready and completed another full ride-to-acceptance run; worker 1 restarted and group membership returned to two. An earlier forced worker crash during the discovered search loop caused group reassignment and replay; after the loop fix, the partition drained. |
| Kafka outage and outbox continuity | Killing Redpanda left both APIs ready but both worker probes unready. A ride request committed and its outbox row remained unpublished (`1`). After broker restart, the unpublished count reached `0`, both worker probes returned 200, and the group lag returned to zero. |
| Redis loss | Killing Redis made all four readiness probes unready. After restart, all returned 200; the route subscribers and recovery workers resumed. A fresh authenticated driver location followed by the full offer/acceptance flow passed. Existing Stage 8.3C tests separately cover supply not being manufactured from stale GPS after actual data loss. |
| Invalid settings and startup dependencies | An invalid role, unavailable PostgreSQL, and unavailable Redis each caused the executable to exit 1 with a bounded startup error. The worker ran ready without `DRIVER_WS_JWT_SECRET`. |
| Migration and shared backing services | Fresh local migration job reached schema version `11`, `dirty=false`. Exactly one PostGIS, Redis, and Redpanda container served all four app containers. |

One low-load measurement observed 10.64–11.95 MiB per API and 12.81–13.54 MiB per worker, with Docker CPU samples around 2.4–2.7% per app container. Redis reported nine connected clients, including two Pub/Sub clients. An API restart reached readiness in **5.06 seconds**, including Compose prerequisite checks. One ride-request-to-cross-API-offer sample was **5.90 seconds**; the full test took 9.95 seconds. These are local snapshots, not capacity or p95 results. Reconciliation startup logs from both workers showed bounded H3 and demand passes.

## Verification gates

| Check | Local result |
| --- | --- |
| `go test -tags=integration -p 1 ./... -count=1` with required PostgreSQL/Redis/Kafka/Stage 8.4 settings | Passed. One earlier parallel run failed because an abandoned disposable ride offered the test driver; stale test rides were cancelled, the test now cancels its own unfinished ride on failure, and the serialized full run passed. |
| `go test -tags=integration -p 1 -cover ./... -count=1` with the same required services | Passed. Coverage remains uneven by package; this is not a platform-wide 80% claim. |
| `go vet ./...`, `gofmt`, `git diff --check`, Compose config validation | Passed. Git emitted only Windows line-ending warnings. |
| Live PostgreSQL conditional offline, unassigned ride/offer eligibility, Kafka broker, Redis, and four-process tests | Passed with required integration flags; no silent dependency skips. |
| Windows `go test -race` | Blocked by the installed MinGW linker (`WaitOnAddress`/`WakeByAddress*` undefined references); this is a host toolchain problem. |
| Linux race suite | Passed `docker build --target test-race -f Dockerfile .`, which runs `go test -race ./...` in the Go 1.25.3 Linux build image. This unit-suite build did not receive live integration-service credentials; live integration was verified separately on the host. |
| `sqlc` and workflow lint | No SQL or workflow changes were made in Stage 8.4. The local `sqlc` and `actionlint` executables were unavailable; prior stage CI checks remain separate. |
| Remote CI and production rollout | Not run. Local containers establish the multi-process result only. |

Automatic approval review rejected an earlier proposed `docker run` test that combined a read-write workspace bind mount, network access, and a database password. Its stated risk was overly broad file access and credential exposure. The live database tests ran from the host instead, and the Linux race suite uses the credential-free Docker build target with `.env` and `.tmp` excluded from the build context.

## Limits and verdict

Matching still holds a ride-row transaction while doing external discovery. The ring-budget fix bounds a real infinite loop, but Stage 8.5 should measure transaction time and dispatch throughput. Worker readiness checks Kafka topic metadata and critical-loop supervision; it does not assert zero group lag or prove that every event completes within a latency target. Redis Pub/Sub can lose instructions while a socket remains connected; PostgreSQL reconnect recovery is the durable path. Mobile push and trusted JWT issuance are external integrations. The local Redpanda topic partition count was created only on a fresh disposable topology; changing existing partitions needs a separate ordering plan.

**Verdict: Stage 8.4 is complete, locally verified.** Real four-process behavior, failure recovery, full required-service integration, and Linux unit race checks passed. Remote CI and production deployment remain unverified; this report does not claim Stage 8.5 capacity readiness.

## 2026-11-26 follow-up review

Reviewed the Stage 8.4 role split and touched runtime paths against callers and the earlier Stage 8.3 reports. The deleted Redis timeout scheduler and matching/Redis helper functions in the uncommitted diff belong to earlier stage replacements; the Stage 8.4 role split did not remove those functions. The Stage 8.4-specific `main` rewrite preserves API and worker responsibilities under separate roles. Three edge cases were corrected without removing another function: a tighter search profile now subtracts candidates already consumed; a clamped ring step advances past the maximum ring instead of searching it again; and an API listener bind failure closes the Redis subscriber before waiting for goroutines. The first search case was reproduced by a failing regression test before the fix.

Focused search and API package tests, `go test -ldflags='-linkmode=internal' ./... -count=1`, `go test -ldflags='-linkmode=internal' -cover ./... -count=1`, and `go vet ./...` passed on Windows using a workspace-local Go cache. The default Windows MinGW linker still prevents ordinary CGO test linking; `-linkmode=internal` was used. This follow-up did not rerun the four-process Compose integration, required-service tagged suite, or Linux race suite after these three small corrections. The original live results above apply to the 2026-11-22 revision.
