# HTTP Transport (`internal/transport/http`)

## Purpose
Composes the HTTP and WebSocket handlers and registers their routes on the caller's `http.ServeMux`. The API entrypoint owns the listener, telemetry wrapper, and shutdown lifecycle.

## Public Interface
`Server`, `NewServer(...) *Server`, and `(*Server).RegisterRoutes(*http.ServeMux)`.

## Dependencies
Relies on `net/http`, `internal/application`, `internal/application/driver`, `internal/application/location`, `internal/config`, `internal/infrastructure/realtime`, `internal/infrastructure/redis`, and `internal/transport/http/handlers`.

## Invariants & Gotchas
Route registration includes `/ws/driver` with a leading slash so the listener matches driver WebSocket upgrades.

Route registration preserves the existing paths. Driver WebSockets require `Authorization: Bearer <driver JWT>` with an HS256 signature, driver UUID `sub`, `rideforge-driver-ws` audience, and unexpired `exp`. The server uses the authenticated subject as the only routing identity; a client-supplied `driver_id` is ignored. The socket origin follows gorilla/websocket's same-origin default for browser requests. This package composes handlers and does not own business rules or the HTTP listener.
The location routes add `/driver/location/session` and require the same bearer identity for HTTP GPS writes. Both transports feed one versioned location service; the HTTP session endpoint changes only the location session, leaving WebSocket offer routing intact.

Stage 8.5B.3 readiness contract:

POST /driver/rides/arrive, /start and /complete synchronously return committed lifecycle state. Accept/reject also require rideforge-driver-lifecycle JWT audience. Existing WS/location tokens retain rideforge-driver-ws scope. Identity is authenticated sub; optional body driver_id must agree. No pprof route is registered on the public mux. See the lifecycle API runbook.

## Human-Approval Required
NO. Transport wiring only.

## Related ADRs
ADR-0014 (API and Service Communication).

## Known Issues / Tech Debt
The WebSocket token issuer is external to this repository. Other HTTP routes still have no authentication or rate limiting.
