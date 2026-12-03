# Stage 8.3A local verification report

Date: 2026-11-18. Scope: cross-process driver offer routing and reconnect recovery. This is local verification; no GitHub Actions run or external push delivery was observed.

## Implemented behavior

- One Redis Pub/Sub channel per API process routes compact ride/driver/session/generation instructions. A bounded 16-worker, 256-item subscriber validates the current Redis session and PostgreSQL offer before a local WebSocket write. The write pump checks both again. No full offer payload is published through Redis.
- A driver connection is registered only after an HS256 JWT with driver UUID `sub`, `rideforge-driver-ws` `aud`, and future `exp` verifies. The Redis session hint has a TTL and atomic compare-and-refresh/delete. A new session replaces an old one. The API rejects new WebSockets when its route subscriber is down.
- Reconnect queries at most 32 pending offers through an indexed PostgreSQL query. Offer status, database deadline, ride matching state, absent assignment, and matching generation are required. Reconnect creates no offer or outbox row.
- Redis telemetry records routing attempted, actual socket write, client ACK, and failures separately by matching generation. ACK requires the authenticated driver, current eligible offer, and matching generation. It does not accept a ride. Old `DELIVERED_WS` / `DELIVERED_PUSH` flags and old `driver:connection` writes were removed.
- No mobile push provider exists in this repository. The unavailable adapter returns an error; neither push acceptance nor driver receipt is claimed. The durable PostgreSQL offer remains recoverable on reconnect. Kafka's existing bounded retry and DLQ path handles routing/fallback errors.
- Migration 000010 adds the partial driver/deadline/ride index for reconnect lookup. Configuration exposes `REDIS_ADDR`, `KAFKA_BROKERS`, `HTTP_ADDR`, and required `DRIVER_WS_JWT_SECRET`.

The selected design uses Redis Pub/Sub for low-cost, targeted ephemeral routing and PostgreSQL for durable offer recovery. Redis Streams and a new Kafka route topic would add a separate durable delivery queue with consumer ownership, replay, and cleanup requirements; the existing PostgreSQL offer already provides the recovery source. Broadcasting offers to all API nodes would expose more data and waste work. Sticky sessions would fail on reconnect to another node.

## Real dependency and process evidence

Disposable containers supplied PostgreSQL 15.13 / PostGIS 3.5.2, Redis 7.4.9, and Kafka 7.5.0. The principal test (`TestOfferRouteAcrossIndependentProcessesAndReconnect`) launched **two separate API subprocesses**, each with its own hub and Redis subscription, while the parent test process acted as an independent offer worker. A driver connected to API B, received the worker's offer on its WebSocket, and ACKed it. The client then connected to API A and recovered the same offer from PostgreSQL. The offer row count stayed one. The test also removed the Redis session hint, verified that fallback failure recorded no socket or push success, and recovered a second pending offer on reconnect. Stale-generation and foreign-driver ACKs were rejected. PostgreSQL integration tests suppressed expired, accepted, superseded, and assigned offers. Redis integration tests proved stale-session removal/refresh fencing and abandoned-route TTL expiry.

One local run measured **9.7 ms** from worker publication to remote WebSocket read. This includes Redis, PostgreSQL lookups, and the loopback socket but is one sample, not throughput or p95 evidence. One reconnect performs one bounded PostgreSQL list query, and each routed write checks PostgreSQL eligibility again. One Redis subscription serves all drivers on an API process; no per-driver subscription exists.

## Commands and results

All Go integration commands set `RIDEFORGE_TEST_DATABASE_URL`, `RIDEFORGE_TEST_REDIS_ADDR`, and `RIDEFORGE_TEST_KAFKA_BROKERS` to the disposable services, with all three `RIDEFORGE_REQUIRE_*_TESTS=1`. Windows Go commands set `GOCACHE` to a writable temporary directory and use `-ldflags='-linkmode=internal'` for the host linker.

| Check | Command / procedure | Result |
|---|---|---|
| Full Go suite | `go test -ldflags='-linkmode=internal' -count=1 ./...` | Passed with PostgreSQL, Redis, Kafka required. |
| Full Linux race suite | `docker run --rm --network host ... golang:1.25.3 go test -race -count=1 -timeout=300s ./...` | Passed with PostgreSQL, Redis, Kafka required. |
| Vet | `go vet ./...` | Passed. |
| Coverage | `go test -ldflags='-linkmode=internal' -cover -count=1 ./...` | Passed with all integrations required. Realtime package statement coverage reported 8.8%; the subprocess test's child execution is outside that package's coverage instrumentation. |
| Principal process test | `go test -ldflags='-linkmode=internal' -run '^TestOfferRouteAcrossIndependentProcessesAndReconnect$' -count=1 -v ./internal/infrastructure/realtime` | Passed; 9.7 ms single observed route-to-read duration. |
| Real Redis restart | The same principal test with `RIDEFORGE_TEST_REDIS_RESTART_CONTAINER=rideforge-83a-redis` against its disposable container | Passed. Both API subscribers logged a temporary EOF; API B accepted a new socket after subscriber readiness recovered. The pending PostgreSQL offer was redelivered without a false push/socket success marker. |
| PostgreSQL eligibility | `go test -ldflags='-linkmode=internal' ./internal/infrastructure/postgres -run TestOfferDeliveryReaderUsesAuthoritativeEligibility -count=1 -v` | Passed. |
| Redis session tests | `go test -ldflags='-linkmode=internal' -count=1 -run '^TestDriverSessionRegistry' ./internal/infrastructure/redis`; Linux `go test -race` with the same filter | Passed. |
| Migration | `migrate ... up`, `down 1`, check index absent, `up 1` against disposable PostGIS | Passed. |
| Generated SQL | `docker run --rm -v <repo>:/src -w /src sqlc/sqlc:1.30.0 generate`, SHA-256 compare of generated files before/after | Passed; no generated drift. |
| Workflow syntax | `rhysd/actionlint:1.7.7 .github/workflows/postgres-schema.yml .github/workflows/kafka-consumer.yml` | Passed. |
| Whitespace | `git -c core.whitespace=cr-at-eol diff --check` | Passed. |

The existing Kafka consumer and outbox broker tests passed in both full non-race and full race suites. They verify Stage 8.2A retries/DLQ and Stage 8.2C relay behavior; the principal multi-process test invokes the offer gateway as an independent worker, so it does not claim a single end-to-end Kafka-to-WebSocket transaction test. No integration test was counted as passing when its required dependency was absent.

## Limits and deployment

- External FCM or other push delivery was **not** tested or configured. A disconnected driver has no immediate push fallback. The worker reports unavailable push and Stage 8.2A can retry/DLQ; reconnect is the recovery path. Provider integration and credentials remain a separate prerequisite for production mobile notification readiness.
- Redis Pub/Sub is ephemeral. A lost instruction while a socket remains connected may not be retried until reconnect. A successful publication means only that a subscriber was targeted; a successful socket write does not prove device processing. There is no exactly-once WebSocket delivery.
- Both route-key deletion and a full disposable Redis restart were injected locally. The restart path is opt-in because normal CI jobs should not restart their shared Redis service. An external FCM endpoint was not executed. Remote CI has not run.
- The driver token issuer is not in this repository. Deploy a trusted issuer sharing `DRIVER_WS_JWT_SECRET`, require TLS for driver sockets, and update clients to send the Bearer token and generation-bound ACK. Other HTTP endpoint authentication remains a separate gap.
- Apply migration 000010 before starting the new API processes. Start APIs with their Redis subscriptions before sending traffic. The project is prelaunch; old query-parameter WebSocket clients and old Redis delivery keys are not supported. Configure a shared Redis/Kafka endpoint and distinct HTTP listeners for each process. Watch `offer_route_subscriber_healthy`, `realtime_websocket_connections`, and route failure counters; alert when a serving API's subscriber health is zero.
