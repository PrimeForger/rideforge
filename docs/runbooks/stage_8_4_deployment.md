# Stage 8.4 runtime and deployment

## Roles and shared services

The same `cmd/api` binary runs with `RIDEFORGE_ROLE=api` or `RIDEFORGE_ROLE=worker`. Two API and two worker processes can share one PostgreSQL/PostGIS database, one standalone Redis deployment, and one Kafka/Redpanda deployment. The four processes can run on one host for a small initial deployment. Keep the backing services durable and backed up according to their own operational requirements.

| Role | Starts | Listeners |
| --- | --- | --- |
| `api` | REST, authenticated driver WebSockets, Redis offer-route subscriber, local surge refresh | `HTTP_ADDR`, `PROBE_ADDR` |
| `worker` | Kafka consumer, matching, outbox relay, offer expiration, heartbeat/offline recovery, H3/GEO and demand reconciliation | `PROBE_ADDR` only |

Workers route offers over Redis to the API that owns the driver socket. PostgreSQL remains the authority for offers and ride/driver state. No worker owns a geographic cell.

## Configuration

Set `DATABASE_URL`, `REDIS_ADDR`, and `KAFKA_BROKERS` for both roles. Set `DRIVER_WS_JWT_SECRET` to the same externally managed 32-byte-or-longer value on every API and the trusted token issuer. Workers do not need the JWT secret. The API uses `HTTP_ADDR` (default `:8080`); both roles use `PROBE_ADDR` (default `:8082`). `KAFKA_CONSUMER_GROUP` defaults to `matching-group` on workers. `SHUTDOWN_TIMEOUT` defaults to 15s. Keep role-specific `SERVICE_NAME` values for telemetry; otherwise the default follows the role.

The application pool defaults to `DATABASE_MAX_OPEN_CONNS=10`, `DATABASE_MAX_IDLE_CONNS=5`, `DATABASE_CONN_MAX_LIFETIME=30m`, and `DATABASE_CONN_MAX_IDLE_TIME=5m`. Two APIs and two workers can therefore open at most 40 application PostgreSQL connections. Reserve another 5–10 for migrations, administration, and monitoring on this local topology. Adjust per-process pool caps before adding replicas; total budget is `replica count × per-process cap` plus non-app connections. `DATABASE_CONNECT_TIMEOUT` defaults to 5s. Worker batch, reconciliation interval/deadline, Kafka retry, and expiration settings remain in `internal/config` and should be kept bounded.

The local Compose file requires `POSTGRES_PASSWORD` and `DRIVER_WS_JWT_SECRET` from an external environment file or environment variables. Do not commit that file. `docker-compose.stage84.yml` exposes host ports 8080/8083 for APIs, 8082/8084 for API probes, 8085/8086 for worker probes, 15433 for PostgreSQL, 16380 for Redis, and 19093 for Redpanda. Change these local host mappings if occupied.

## Startup and migration

1. Drain old outbox publishers and pending rows before applying migration 000006's ordering protocol. Stop old demand writers before switching to the Stage 8.3C versioned projection. Clear incompatible **derived prelaunch** demand keys only as part of that coordinated protocol switch. Do not overlap old and new binaries using incompatible protocols.
2. Run the migration chain once as a dedicated deployment job. The application processes never run migrations. The local Compose `migrate` one-shot job does this and requires a healthy PostGIS container. Check the migration job exit code before starting roles.
3. Create the required Kafka topics before workers start. The local `kafka-init` job creates the fresh disposable topology with two partitions each for `ride.events`, `ride.events.dlq`, and `match.events`; it leaves existing topics untouched. Do not change an existing topic's partition count without an ordering compatibility plan.
4. Start APIs, confirm `/readyz`, then start workers. In Compose, dependency health checks and one-shot jobs enforce the prerequisites. On a fresh local checkout with a private environment file, run `docker compose --env-file <private-env-file> -f docker-compose.stage84.yml up -d --build` and check `docker compose --env-file <private-env-file> -f docker-compose.stage84.yml ps`.
5. Driver clients must use trusted JWTs and the authenticated location session plus increasing sequence contract. After Redis data loss, require a fresh authenticated GPS update before treating a driver as discoverable.

## Probes and supervision

`/livez` reports a running process and does not fail for a short dependency outage. `/readyz` checks the process lifecycle, PostgreSQL ping, and Redis ping. API readiness also requires an active Redis offer-route subscription. Worker readiness checks Kafka `ride.events` metadata; a fatal consumer or critical-loop exit ends the process with a nonzero code. Probe checks use a one-second request deadline. `/metrics` exposes role-local Prometheus metrics. Keep the probe port internal to the deployment network in production.

Route traffic only to ready APIs. Restart failed workers and APIs with the process supervisor. Watch Kafka group membership and lag, DLQ rate, outbox backlog/claim age, offer expiration backlog/delay, Redis subscriber health, reconnection recovery, H3/demand reconciliation failures, PostgreSQL pool saturation, and process restart counts. A healthy probe confirms dependency reachability and active loop supervision, but does not prove zero event lag or end-to-end offer delivery; monitor those separately.

## Shutdown, failure, and scaling

Send SIGTERM and allow at least `SHUTDOWN_TIMEOUT` plus a small supervisor margin (the local Compose grace period is 20s). The role becomes unready, cancels new work, closes active sockets or the consumer, waits for its loops, and closes database/Redis/Kafka clients. An interrupted Kafka message is replayable, an outbox claim expires, and an unexpired offer remains in PostgreSQL for reconnect or deadline recovery. Redis Pub/Sub instructions are ephemeral; WebSocket reconnect queries the authoritative offer table.

Scale API replicas by giving each process a distinct listener and probe address while sharing the JWT verifier, PostgreSQL, Redis, and Kafka settings. Scale workers with the same Kafka consumer group and shared services. Effective consumer parallelism is bounded by topic partitions; outbox, expiration, and recovery workers can overlap because their PostgreSQL claims or version fences protect authoritative effects. Budget database connections before scaling. No singleton or geographic ownership lease is required.

During a Redis outage, API and worker readiness drops. On recovery, the subscriber resubscribes, and status/demand/H3 reconciliation resumes; stale location sessions must not manufacture fresh GPS. During a Kafka outage, APIs can still commit rides and outbox events while workers become unready. Once Kafka returns, the relay publishes pending rows and consumption resumes. A PostgreSQL outage prevents both roles from safely accepting or processing work.

For rollback, stop new workers and APIs, wait for in-flight operations to settle, and inspect outbox claims and Kafka lag. Roll back only to a binary compatible with the applied schema, outbox order, driver location sessions, and versioned demand protocol. Do not run old and new incompatible publishers or demand writers together. Application rollback does not automatically reverse migrations; follow `migrations/README.md` and preserve authoritative PostgreSQL data. Bring compatible APIs up before workers, then reconnect drivers and request fresh GPS if Redis state was lost.

## Verification command

Discovery work settings `DISCOVERY_MAX_RAW_CANDIDATES` (default200) and `DISCOVERY_TIMEOUT` (default2s) are optional environment values for the worker. When overriding them in Compose, set the worker environment explicitly in an override; current topology defaults use Config.Load. No B2C schema migration, H3 resolution change, Redis reindex or location-client change is required. Existing pending matching work remains generation/deadline fenced. Roll out the compatible worker binary and observe bounded discovery metrics, authorization batches and transaction latency. Rollback to the prior migration-000008-compatible binary restores prior discovery limitations; do not clear durable rides, processed markers, pending outbox rows or spatial indexes.

Stage 8.5B.2B adds `OUTBOX_POLL_INTERVAL` (default `100ms`, valid `50ms`–`2s`) to the shared Compose app environment; only worker roles run the relay. Recoverable relay-pass errors wait two seconds. The Kafka producer uses one-message batches with synchronous RequireAll and the existing ten-second write timeout. No extra database connection or migration is required beyond the applicable 000008 policy schema. Existing rows and fenced leases remain compatible across these B2B settings. Increase the interval to reduce idle SQL load, or deploy a migration-000008-compatible earlier binary to revert producer batching. Preserve durable rows/offsets and do not mix pre-policy binaries. See the B2B verification report for measured costs and rollback limits.

With the local topology running, the Stage 8.4 integration test uses `STAGE84_API1_URL`, `STAGE84_API2_URL`, `POSTGRES_TEST_DSN`, `REDIS_TEST_ADDR`, `DRIVER_WS_JWT_SECRET`, and `RIDEFORGE_REQUIRE_STAGE84_TESTS=1`. Run `go test -tags=integration ./cmd/api -run TestStage84RealAPIWorkerOfferFlow -count=1`. The optional API termination variant also sets `STAGE84_EXPECT_API2_STOP=1`, `STAGE84_API2_PROBE_URL`, and `STAGE84_OFFER_READY_FILE`; stop `api-2` after the marker file appears. Use only disposable local services for failure injection.

### Disposable capacity replicas

`docker-compose.capacity.yml` extends this topology for controlled local comparisons,
using the already built reference API/worker images and distinct probe ports.
The capacity runner selects two or four APIs/workers and removes unused owned
replicas on the next disposable reset. It never changes topic partitions.
Four group members with two partitions still have only two assigned consumers;
the other workers continue relays/reconciliation and consume connections/CPU.
Eight application processes can reserve 80 PostgreSQL connections; the benchmark
observer is capped at eight, with administration/monitoring needing the remainder
of the configured 100. These local comparisons do not establish cloud capacity.
The capacity override introduces no deployment schema or production setting.
To roll back the experiment, recreate the disposable base topology without the
override and remove only its owned orphan replicas. Preserve durable production
data, topic offsets and all historical measurement artifacts.


## Stage 9 credential cutover

The historical HS256 deployment contract in this runbook is superseded for current consumer APIs by [Firebase authentication configuration](firebase_authentication.md). Configure explicit environment/project/ADC and App Check acceptance, apply migration 000009 and reviewed identity/driver mappings, and cut over APIs together. Do not deploy legacy body-identity routes as rollback. Workers continue PostgreSQL-authoritative processing without Firebase credentials. Probe/metrics ports must remain private; public API metrics registration is removed. Stage 8 historical artifacts remain evidence for their original source and credential fixtures only.
