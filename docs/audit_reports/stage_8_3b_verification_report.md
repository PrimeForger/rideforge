# Stage 8.3B local verification report

Date: 2026-11-21. Scope: ordered driver location updates and availability projections across API processes. This report records local checks only; remote CI was not run.

## Audit and implementation

The prior WebSocket path checked a Redis sequence before separate GEO, H3, hash, and heartbeat writes. A paused older request could therefore overwrite a newer location. The HTTP path accepted an unauthenticated body driver ID without a sequence. Status projections and location writes could interleave, restoring BUSY or OFFLINE drivers to spatial supply. H3 mapping and cell-set expiration could also disagree. These defects were confirmed in the code before the implementation plan was written.

Both transports now use `DriverLocationService.ProcessLocation`. The authenticated JWT subject establishes driver identity; HTTP requires the same audience as the WebSocket token and a server-issued location session from `POST /driver/location/session`. WebSocket connection registration sends `driver.location.session`. A positive sequence increases within that session across either transport. Registration of a new session invalidates the prior one and permits a sequence reset. Accepted `(session, sequence)` lives in the driver hash without its own TTL; loss of the session registry rejects old requests until authenticated re-registration. A separate location-session key preserves Stage 8.3A offer routing when HTTP creates a new location session.

One Redis Lua invocation checks session, sequence, and projected ONLINE status, then updates GEO, old/new H3 membership, cell mapping, location hash, and heartbeat without interleaving from another client. It returns accepted, duplicate, stale, obsolete-session, or ineligible. Rejected requests do not refresh location freshness. Wrong-type key checks run before script mutation because Redis does not roll back earlier script commands after a later error. Status projection uses PostgreSQL `status_revision` from migration 000011; its Redis script rejects older revisions and atomically removes GEO, H3, and heartbeat on transitions. Discovery filters status, heartbeat, mapping, and freshness. Recovery repairs only when its PostgreSQL snapshot still matches the accepted Redis version and coordinates.

## Evidence

Disposable services: PostgreSQL 15.13 with PostGIS 3.5, Redis 7.4.7, and Kafka 7.5.0. Host and Linux container Go version: 1.25.3. Windows Go commands used a workspace `GOCACHE` and `-ldflags='-linkmode=internal'` because of the host MinGW linker. Tests set `RIDEFORGE_REQUIRE_REDIS_TESTS=1` and `RIDEFORGE_REQUIRE_POSTGRES_TESTS=1` when those integrations were required.

| Check | Local result |
|---|---|
| Real Redis integration (`go test -tags=integration -count=1 ... ./internal/infrastructure/redis`) | Sequence 100/101, duplicate/stale rejection, independent clients, cross-cell movement, session replacement, status revision fence, stale recovery refusal, freshness filtering, wrong-type execution failure, state loss, and unavailable Redis passed. |
| Real PostgreSQL integration (`go test -tags=integration -count=1 ... ./internal/infrastructure/postgres`) | PostgreSQL ONLINE/BUSY revisions and stale Redis ONLINE rejection passed. |
| Two independent API subprocesses (`TestLocationOrderingAcrossIndependentAPIProcesses`) | Cross-transport ordering, concurrent HTTP updates to both processes in two scheduling orders, sequence reset, duplicate/obsolete-session responses, BUSY rejection, final GEO/H3 state passed. |
| Existing offer route subprocess (`TestOfferRouteAcrossIndependentProcessesAndReconnect`) | Passed with new WebSocket session welcome. |
| Kafka and outbox broker regression (`go test -count=1 ... ./internal/infrastructure/kafka ./internal/infrastructure/outbox`) | Passed against disposable Kafka 7.5.0. |
| Full coverage (`go test -tags=integration -cover -count=1 ... ./...`) | Passed with required PostgreSQL, Redis, and Kafka. Location package reported 75.4% statement coverage; realtime subprocess execution is outside the parent's coverage instrumentation. |
| Full Linux race (`golang:1.25.3 go test -race -count=1 -timeout=300s ./...`) | Passed with required PostgreSQL and Redis, including the two-process test. Kafka broker regressions were run in the full Windows suite above. |
| Tagged Linux integration race (`go test -race -tags=integration -count=1 ... ./internal/infrastructure/redis ./internal/infrastructure/postgres`) | Passed against disposable Redis and PostGIS. |
| Actual Redis restart (`TestLocationAfterActualRedisRestart`, opt-in disposable container) | Passed: old location session rejected after restart and simulated projection loss; new session remained ineligible until an ONLINE projection was restored, then sequence 1 was accepted. |
| `go vet ./...`; Go formatting; `git -c core.whitespace=cr-at-eol diff --check` | Passed. |
| `rhysd/actionlint:1.7.7` on PostgreSQL and Kafka workflows | Passed. |
| Migration 000011 `up`, `down 1`, `up 1`; pinned `sqlc/sqlc:1.30.0` regeneration twice with generated-file hash comparison | Passed; generated output was stable. |

A local single-client benchmark of 1,772 accepted same-cell Redis updates reported **3.095 ms/op** through Windows-to-Docker loopback. It includes client, networking, and Redis execution on this machine; it is not production throughput or p95 evidence. The normal GPS path performs one Redis script and no PostgreSQL read, with no per-driver lock or goroutine.

## Changed files

The main protocol and atomic mutation are in `internal/application/location/driver_location_service.go` and `internal/infrastructure/redis/location_atomic.go`. Location session fencing uses `internal/infrastructure/redis/driver_session_registry.go` and `internal/infrastructure/realtime/client.go`; HTTP identity and responses use `internal/transport/http/handlers/driver_handler.go` and `websocket_handler.go`. Status revisions use `migrations/000011_driver_status_revision.*.sql`, `internal/infrastructure/postgres/queries/drivers.sql`, generated `drivers.sql.go`/`models.go`, `driver_repository.go`, and `internal/application/event_router.go`. Spatial recovery and lookup changes are in the Redis GEO/H3 adapters and `internal/application/location/h3_recovery_service.go`. Metrics, wiring, ports, integration tests, affected module READMEs, the implementation plan, this report, `docs/STATUS.md`, and the session record were updated as part of the same stage.

## Limits and rollout

- PostgreSQL and Redis cannot commit atomically. After a PostgreSQL BUSY/OFFLINE commit and before its Redis projection, discovery may briefly see an old ONLINE candidate. PostgreSQL assignment/acceptance guards remain authoritative and reject ineligible drivers. A failed projection is retried through the existing event path; full reconciliation after prolonged outage belongs to Stage 8.3C.
- Redis Lua here uses keys derived inside the script and assumes one shared standalone Redis logical deployment. Redis Cluster cross-slot operation is not claimed.
- Existing clients must adopt the prelaunch breaking contract: trusted driver JWT, server-issued `instance_id` and `session_id`, positive increasing `seq`, and location fields. HTTP returns 202 accepted, 200 duplicate, 409 stale/obsolete/ineligible, 400 invalid, and 503 storage outage. WebSocket sends `driver.location.result` for each update. No legacy unauthenticated HTTP path remains.
- A Redis restart or loss of the location-session key requires authenticated session re-registration. Missing projected ONLINE state fails closed. Stage 8.3C must rebuild durable discovery state after broader Redis loss.
- The external JWT issuer, mobile push provider, and remote CI were not exercised in this local stage.

**Readiness verdict:** Stage 8.3B is locally verified for the shared-Redis, multi-process design. Production readiness still depends on client rollout and the documented cross-database recovery limits.
