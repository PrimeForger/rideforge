# Real-Time Gateway & WebSocket Hub (`internal/infrastructure/realtime`)

## Purpose

Manages active WebSocket connections with driver mobile apps, heartbeat monitoring, and offer dispatch notifications.

## Public Interface

`Hub`, `Client`, `OfferRouteBus`, `OfferRouteSubscriber`, `DriverOfferGateway`, `UnavailablePushNotifier`, `HeartbeatRecoveryWorker`.

## Dependencies

`github.com/gorilla/websocket`, `internal/ports`, Redis, PostgreSQL offer reader, and `go.uber.org/zap`.

## Invariants & Gotchas
`OfferRouteSubscriber.Stop` closes the active subscription to interrupt a blocked receive during API shutdown and marks the subscriber unready. `Hub.CloseAll` closes local WebSockets so handlers can finish before the shutdown deadline.


Each API process subscribes to one Redis Pub/Sub channel before serving sockets. Redis session routes use a TTL and compare-and-refresh/delete; one session per driver is current. Routed instructions contain IDs and generation only. The subscriber validates the current session and PostgreSQL offer before the local write. The write pump checks eligibility again and reports actual WebSocket write success. Reconnect reads at most 32 eligible offers from PostgreSQL. A WebSocket write is transport evidence, not device receipt; client ACK and PostgreSQL acceptance are distinct. Pub/Sub may lose messages; reconnect is the durable recovery path. The unavailable push adapter always returns an error.
The socket also registers an independent location session and sends `driver.location.session` before offers. Each location message is answered by the single write pump with `driver.location.result` and a fixed outcome. A location session replaced by HTTP does not displace the live offer route. Both transports use the same application location service and Redis sequence fence.

## Human-Approval Required

Yes.

## Related ADRs

ADR-0014 (API and Service Communication), ADR-0021 (Failure and Degradation Strategy).

## Known Issues / Tech Debt

No mobile push provider is configured. If a Pub/Sub instruction is lost while the client stays connected, it will not be retried until reconnect; PostgreSQL offer expiry and acceptance remain authoritative.
