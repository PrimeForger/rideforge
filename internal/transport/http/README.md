# HTTP Transport (`internal/transport/http`)

## Purpose
Composes the HTTP and WebSocket handlers and registers their routes on the caller's `http.ServeMux`. The API entrypoint owns the listener, telemetry wrapper, and shutdown lifecycle.

## Public Interface

`SecureHandler`, `BearerCredential`, `Server.SetSessionRevalidator` and `Server.SetSessionSecurityObserver` compose the trusted identity boundary and long-lived session checks.
`Server`, `NewServer(...) *Server`, and `(*Server).RegisterRoutes(*http.ServeMux)`.

## Dependencies
Relies on `net/http`, `internal/application`, `internal/application/driver`, `internal/application/location`, `internal/config`, `internal/infrastructure/realtime`, `internal/infrastructure/redis`, and `internal/transport/http/handlers`.

## Invariants & Gotchas

`Server.SetSessionSecurityObserver` installs audit/metrics for revoked or expired connections. Query parameters are unsupported and rejected before handling; query-bearing requests are excluded from HTTP tracing to avoid URL credential capture. Fresh sensitive-provider checks follow authenticated distributed quotas.


`SecureHandler` is the default-deny outer API boundary, and `BearerCredential` enforces one bounded bearer header. Every business path is explicitly classified in identity_boundary.go; unknown paths are denied. No consumer path is public. Bootstrap is verified but does not require a prior mapping. `Server.SetSessionRevalidator` supplies bounded socket checks. Metrics remain on the private probe listener. See the complete route inventory in docs/audit_reports/stage_9_authentication_audit_report.md.

Route registration includes `/ws/driver` with a leading slash so the listener matches driver WebSocket upgrades.

Route registration preserves existing paths behind the Firebase boundary. Native WebSockets require a Firebase phone ID token in the Authorization bearer header and resolve the internal driver through PostgreSQL mapping. Origin-bearing requests are rejected. This package composes handlers and does not own business rules or the HTTP listener.
The location routes add `/driver/location/session` and require the same bearer identity for HTTP GPS writes. Both transports feed one versioned location service; the HTTP session endpoint changes only the location session, leaving WebSocket offer routing intact.

Stage 8.5B.3 readiness contract:

POST /driver/rides/arrive, /start and /complete synchronously return committed lifecycle state. Accept/reject require a trusted principal and an eligible owned offer. Optional body driver_id must agree with the internal principal. Historical HS256 scopes remain direct-handler test fixtures only. No pprof route is registered on the public mux. See the lifecycle API runbook.

## Human-Approval Required
NO. Transport wiring only.

## Related ADRs
ADR-0014 (API and Service Communication).

## Known Issues / Tech Debt
The WebSocket token issuer is external to this repository. Other HTTP routes still have no authentication or rate limiting.
