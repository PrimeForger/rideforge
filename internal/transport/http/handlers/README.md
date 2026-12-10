# HTTP Handlers (`internal/transport/http/handlers`)

## Purpose

Decodes ride and driver HTTP requests, writes HTTP responses, and upgrades driver WebSocket connections. Ride creation requires pickup and destination coordinates.

## Public Interface

`RideHandler`, `NewRideHandler`, `DriverHandler`, `NewDriverHandler`, `WebSocketHandler`, and `NewWebSocketHandler`. Their exported methods handle the routes registered by the parent transport package.

## Dependencies

Uses `net/http`, `internal/application`, `internal/application/driver`, `internal/application/location`, `internal/config`, `internal/domain/driver`, `internal/ports`, `internal/infrastructure/realtime`, `internal/infrastructure/redis`, `github.com/google/uuid`, and `github.com/gorilla/websocket`.

## Invariants & Gotchas

Handlers validate and map transport input before invoking application services. The WebSocket handler verifies a signed, unexpired driver JWT with the `rideforge-driver-ws` audience and uses its `sub` as the routing identity. It rejects a WebSocket connection while the offer route subscriber is unavailable. The upgrader applies gorilla/websocket's default same-origin check for browser requests, then delegates client lifecycle to the realtime adapter.
Ride creation rejects client region fields and invalid or missing coordinates. Unsupported and ambiguous geographic coverage returns HTTP 422; infrastructure failures return HTTP 503 without exposing database details.
`POST /driver/location/session` and `/driver/location` require the same signed driver subject. The body driver ID, if present, must match it. Location updates require a server-issued instance/session pair and a positive sequence; accepted, duplicate, stale, obsolete, ineligible, malformed, and unavailable results map to distinct HTTP statuses.

Stage 8.5B.3 readiness contract:

`RideLifecycleHandler` and `NewRideLifecycleHandler` map assigned arrival/start/completion to RideService. A separately scoped rideforge-driver-lifecycle token is required, including accept/reject; WS audience is not broadened. Lifecycle input is bounded to4KiB, UUIDs validated, identity comes from sub. Successful exact-state replay returns200; wrong assignment403, invalid transition409, unavailable/uncertain commit503 with safe replay. Profiling stays off public routers.

## Human-Approval Required

NO. Transport request and response mapping only.

## Related ADRs

ADR-0014 (API and Service Communication), ADR-0023 (Security and Secret Management).

## Known Issues / Tech Debt

The trusted driver token issuer is outside this repository; several other HTTP commands (including availability) still need launch-stage authentication hardening.
