# HTTP Handlers (`internal/transport/http/handlers`)

## Purpose

Decodes ride and driver HTTP requests, writes HTTP responses, and upgrades driver WebSocket connections. Ride creation requires pickup and destination coordinates.

## Public Interface

`RideHandler`, `NewRideHandler`, `DriverHandler`, `NewDriverHandler`, `WebSocketHandler`, and `NewWebSocketHandler`. Their exported methods handle the routes registered by the parent transport package.

## Dependencies

Uses `net/http`, `internal/application`, `internal/application/driver`, `internal/application/location`, `internal/config`, `internal/domain/driver`, `internal/ports`, `internal/infrastructure/realtime`, `internal/infrastructure/redis`, `github.com/google/uuid`, and `github.com/gorilla/websocket`.

## Invariants & Gotchas

Session close precedes a one-second best-effort security audit. Profile evidence is shared between GPS and socket checks for at most fifteen seconds; provider status evidence is shared by verified login identity for at most 45 seconds. Handler ownership denials are observable without identity labels.


Stage 9 supersedes the historical HS256 production contract below: production routes receive an authoritative internal principal from SecureHandler. Rider/driver actors derive from that principal; inconsistent legacy body IDs are denied. NewServer receives an empty legacy secret in the real API, so historical direct-handler token fixtures are not a production bypass. Native sockets reject browser Origin and URL credentials, close at credential expiry and revalidate accounts/provider evidence every five seconds. Atomic session installation, predecessor fencing and reconnect recovery are preserved.


Handlers validate input and use trusted internal principal IDs before invoking application services. WebSocket upgrades reject browser Origins and unavailable offer routing, bind the authorized driver, and delegate fenced lifecycle to the realtime adapter. Legacy HS256 validation is isolated to direct component fixtures; the real API supplies an empty legacy secret.
Ride creation rejects client region fields and invalid or missing coordinates. Unsupported and ambiguous geographic coverage returns HTTP 422; infrastructure failures return HTTP 503 without exposing database details.
`POST /driver/location/session` and `/driver/location` require the same signed driver subject. The body driver ID, if present, must match it. Location updates require a server-issued instance/session pair and a positive sequence; accepted, duplicate, stale, obsolete, ineligible, malformed, and unavailable results map to distinct HTTP statuses.

Stage 8.5B.3 readiness contract:

`RideLifecycleHandler` and `NewRideLifecycleHandler` map assigned arrival/start/completion to RideService. A separately scoped rideforge-driver-lifecycle token is required, including accept/reject; WS audience is not broadened. Lifecycle input is bounded to4KiB, UUIDs validated, identity comes from sub. Successful exact-state replay returns200; wrong assignment403, invalid transition409, unavailable/uncertain commit503 with safe replay. Profiling stays off public routers.

## Human-Approval Required

NO. Transport request and response mapping only.

## Related ADRs

ADR-0014 (API and Service Communication), ADR-0023 (Security and Secret Management).

## Known Issues / Tech Debt

Managed Firebase staging, real mobile OTP and App Check acceptance remain separate launch gates. Historical direct-handler HS256 fixtures do not certify provider behavior.

Unavailable driver commands map to HTTP 409. Active-trip offline rejection preserves BUSY GPS; unknown dependency errors remain 503 without provider details.
