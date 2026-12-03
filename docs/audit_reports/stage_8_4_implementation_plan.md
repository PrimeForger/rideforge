# Stage 8.4 implementation plan

## Current runtime and confirmed defects

`cmd/api` starts the HTTP server, Redis offer-route subscriber, Kafka consumer, outbox relay, offer expiration, heartbeat recovery, H3 recovery, demand recovery, and surge refresh in one process. A Kafka error reaches `main`, but an unexpected exit from another critical loop is not supervised. The subscriber exposes `Ready()` and retries Redis subscription failures, but there is no role readiness endpoint. `NewContainer` opens PostgreSQL and Redis without exposing their handles for shutdown. PostgreSQL uses the unbounded `database/sql` default pool. The only Compose file starts dependencies, with no migration or application roles.

## Roles and responsibility inventory

| Component | Dependencies | Current role | Stage 8.4 role | Restart and multi-replica safety |
| --- | --- | --- | --- | --- |
| HTTP and driver WebSockets | PostgreSQL, Redis, local hub | combined | API | Local sockets disappear on restart; Redis session fencing and PostgreSQL reconnect offers recover. |
| Redis offer-route subscriber | Redis, PostgreSQL, local hub | combined | API | One per API instance; resubscribes, reports unready during outage. |
| Kafka event consumer and matching | Kafka, PostgreSQL, Redis | combined | worker | One consumer group; PostgreSQL claims, versions, and processed-event records fence repeats. Parallelism depends on partitions. |
| Outbox relay | PostgreSQL, Kafka | combined | worker | Claims and leases recover; any worker can publish. |
| Offer expiration | PostgreSQL, Redis | combined | worker | Ride lock and conditional update allow concurrent scans. |
| Heartbeat/offline recovery | Redis, PostgreSQL | combined | worker | Duplicate offline attempts need a current-state guard; retain worker retry on outage. |
| H3/GEO recovery | PostgreSQL, Redis | combined | worker | Revision/session/sequence fences allow overlapping pages. |
| Demand recovery | PostgreSQL, Redis | combined | worker | Ride version fence allows overlapping pages. |
| Surge policy refresh | PostgreSQL, local cache | combined | API | Every API needs its own local cache; repeated reads are safe. |

## Audit answers

| Question | Confirmed answer after implementation |
| --- | --- |
| 1–2. Binary launch and API background work | The former binary started all HTTP, Kafka, outbox, expiration, and recovery loops together. The API role now starts HTTP/WebSocket, Redis route subscription, and its local surge refresh only. |
| 3–4. HTTP/WebSocket and Kafka ownership | Only the API needs the client-facing listener and local socket hub. Only workers consume Kafka and run matching. |
| 5–6. Replicas and singleton work | Outbox claims, ride/offer transactions, processed-event IDs, status revisions, and Redis recovery fences permit replica overlap. Heartbeat recovery now conditionally changes ONLINE rows. No current job needs a global singleton. |
| 7–9. Independent roles and offer routing | An API serves requests without a dispatch consumer. A worker has only a lightweight probe listener and routes offers through Redis to the API that owns the socket. |
| 10–12. Fatal component exits | Consumer errors and unexpected critical-loop exits reach the role supervisor and cause nonzero exit. The API subscriber becomes unready, retries subscription, and is forcibly closed on shutdown. Outbox loop exit fails the worker. |
| 13. Recovery and expiration ownership | Each worker starts expiration, heartbeat, H3, and demand reconciliation. They may overlap; their authority and projection fences prevent duplicate effects. |
| 14. SIGTERM | Readiness drops, context cancels, sockets or consumer close, loops finish under `SHUTDOWN_TIMEOUT`, and dependencies close. |
| 15–18. Endpoints, pools, probes, migrations | Runtime addresses come from configuration; local Compose names are not production endpoints. Pools are bounded to 10 open/5 idle per role by default. Role probes check live dependencies. A one-shot migration job runs before app replicas. |
| 19–20. Single-instance assumptions and local memory | The WebSocket hub and surge snapshot are process-local by design. PostgreSQL, Redis, and Kafka hold cross-process authority or routing. No business correctness depends on a local mutex or map. |

## Role design

Use one binary and `RIDEFORGE_ROLE=api|worker`. Start only the loops owned by that role. Construct a shared dependency graph initially, but the worker never starts an HTTP listener or Redis route subscriber and offer delivery uses the Stage 8.3A cross-process gateway. API never starts a Kafka consumer, outbox relay, expiration, or reconciliation loop. A small role-specific probe listener reports liveness and readiness; readiness requires the role's active loops and bounded live dependency checks. Unexpected critical-loop exit cancels the process and produces a nonzero exit. Signal shutdown marks readiness false before cancellation and closes dependencies after goroutines exit, subject to a bounded deadline.

Keep PostgreSQL, Redis, and Kafka addresses external. Add bounded PostgreSQL pool settings, role-specific probe address, shutdown timeout, and strict validation of new settings. Keep the existing `matching-group` and `ride.events` topic. Do not create geographic ownership or a singleton leader.

## Deployment, budget, and tests

Extend Compose with a dedicated one-shot migration job, two APIs, and two workers sharing one PostGIS, Redis, and Redpanda service. API listeners and probe ports are distinct. Set a per-process PostgreSQL maximum of 10 open/5 idle connections by default: two APIs plus two workers permit at most 40 application connections, with a small separate migration/admin allowance. Idle/lifetime caps prevent long-lived stale connections. A single host can run all four processes initially; the independent roles are scaling boundaries, not a four-VM requirement.

Test role selection/configuration, readiness transitions, abnormal loop exit, and shutdown. Build the binary, run real dependency integration and four separate OS processes, then inject API, worker, Redis, and Kafka failures. Use required integration flags so tests cannot silently skip. Run full Go suite, vet, coverage, Linux race, workflow lint, and diff checks. Measure startup/readiness, shutdown, idle resource use, connection counts, and small-sample latency when possible. Record any unexercised path plainly.

## Rollout, rollback, and limits

Run migrations once before starting replicas; drain incompatible older publishers and demand writers per Stages 8.2C/8.3C, clear only prelaunch derived demand keys when switching protocols, and require client location sessions plus a trusted shared JWT secret. Bring up both APIs before workers so offer routing has subscribers. Stop workers before rolling back to the combined binary and do not overlap old/new outbox or demand protocols. Reconnect clients and send fresh GPS after Redis loss. Matching's long ride-row transaction, mobile push provider, and full Stage 8.5 capacity validation remain separate work.
