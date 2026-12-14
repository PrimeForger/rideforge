# Real-Time Gateway & WebSocket Hub (`internal/infrastructure/realtime`)

## Purpose

Manages active WebSocket connections with driver mobile apps, heartbeat monitoring, and offer dispatch notifications.

## Public Interface

`Hub`, `Client`, `OfferRouteBus`, `OfferRouteSubscriber`, `DriverOfferGateway`, `UnavailablePushNotifier`, `HeartbeatRecoveryWorker`.

## Dependencies

`github.com/gorilla/websocket`, `internal/ports`, Redis, PostgreSQL offer reader, and `go.uber.org/zap`.

## Invariants & Gotchas
`OfferRouteSubscriber.Stop` closes the active subscription to interrupt a blocked receive during API shutdown and marks the subscriber unready. `Hub.CloseAll` closes local WebSockets so handlers can finish before the shutdown deadline.


Each API process subscribes to one Redis Pub/Sub channel before serving sockets. Redis session routes use a TTL and compare-and-refresh/delete; one session per driver is current. Routed instructions contain IDs and generation only. The subscriber validates the current session and PostgreSQL offer before the local write. The write pump checks eligibility again and reports actual WebSocket write success. Reconnect reads at most 32 eligible offers from PostgreSQL. A WebSocket write is transport evidence, not device receipt; client ACK and PostgreSQL acceptance are distinct. The unavailable push adapter always returns an error.
Connected recovery uses one paged PostgreSQL sweep per API: at most 128 eligible rows per second, two-second query deadline, and the existing 256-item queue/16 workers. Only locally connected owners are queued. Each connection tracks at most 32 ride/generation identities, permits three recovery attempts spaced at least two seconds apart, and suppresses recovery after a validated ACK. New connections start fresh. Normal route duplicates and in-flight ACK races remain possible. Sweep time increases with the global pending set and queue/dependency pressure; recovery is bounded best effort before authoritative expiry, not guaranteed device delivery. No polling occurs on GPS updates.
Socket registration atomically installs both existing Redis session keys, then installs the local client under a separate five-second registration gate. The gate excludes welcome writes and offer reads. Welcome precedes offers. Immutable predecessor checks fence stale Redis command retries; cleanup uses session and client identity. A location session replaced by HTTP does not displace the live offer route. Both transports use the same application location service and Redis sequence fence. Queued offer validation retains the caller context and caps socket writes at ten seconds or the caller deadline.
The write pump observes offer queue wait and the `WriteJSON` call separately. A successful write still does not prove device receipt; the benchmark measures a client-side receive timestamp.

PostgreSQL-backed offer routing and recovery tests provision an ACTIVE internal account and an APPROVED driver through `internal/testsupport/identityfixture.ApproveDriver`. A legacy driver row alone does not establish operational eligibility. These fixtures exercise the authoritative account and approval checks while retaining the existing cross-process routing, reconnect, and pending-offer recovery assertions; they do not verify Firebase credentials.

## Human-Approval Required

Yes.

## Related ADRs

ADR-0014 (API and Service Communication), ADR-0021 (Failure and Degradation Strategy).

## Known Issues / Tech Debt

No mobile push provider is configured. Recovery may exhaust its bounded attempts or miss short-lived offers under overload. PostgreSQL offer expiry and acceptance remain authoritative. Mixed deployment with older unconditional session-registration writers cannot provide the new registration retry guarantee; update API processes together or drain old APIs.
