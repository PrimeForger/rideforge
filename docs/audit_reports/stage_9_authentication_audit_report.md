# Stage 9 authentication audit

Date: 2026-12-13. Audit baseline: local working tree, Stage 8.5C implementation.
Pre-existing change: `.gitignore` (one deleted line); preserve it and all historical artifacts.

## Confirmed findings

`internal/transport/http/routes.go` registers twelve business routes without a global authentication boundary. `RideHandler.CreateRide` trusts body rider_id. `GoOnline`, `GoOffline`, and `RegisterPushToken` trust body driver_id. Location/session, response and lifecycle handlers verify locally signed HS256 JWTs; there is no production identity issuer implementation. JWT subjects are parsed as driver UUIDs. Socket authentication uses a bearer header, not query identity, but does not enforce credential expiry after upgrade. Gorilla's default Origin policy is same-origin; no browser realtime application is present. Firebase identity, accounts, rider profiles, approval state, business-session revocation, and distributed HTTP abuse limits are absent.

Offer response commands enter the outbox before checking current offer ownership. Workers subsequently validate authoritative offer/generation/deadline, driver state and regional grants. Preserve and extend these checks. Ride lifecycle already checks assignment ownership transactionally. Atomic socket/location registration, predecessor replacement, identity-fenced hub installation, context-aware queued delivery and reconnect recovery exist locally and must remain intact.

PostgreSQL migrations are root schema authority; sqlc v1.30.0 generates grouped query constants. Existing riders are UUID references in rides, without a rider table. Driver IDs must survive identity migration. Existing geographic grants are separate from authentication and must remain authoritative. No administrative HTTP routes exist.

## Complete route inventory

| Listener / route | Previous boundary | Selected classification |
| --- | --- | --- |
| POST /accounts/bootstrap (new) | absent | Verified Firebase identity; idempotent mapping; no client roles/linking |
| POST /rides | body rider_id | Authenticated rider; derive rider from principal |
| POST /driver/online | body driver_id | Own approved driver, active account |
| POST /driver/offline | body driver_id | Own driver, active account; reject active-assignment offline changes (409) |
| POST /driver/location/session | legacy JWT | Own approved driver or suspended driver with active assignment |
| POST /driver/location | legacy JWT | Same; session/sequence fencing and bounded evidence |
| GET /ws/driver | legacy JWT | Same; native bearer header; reject browser Origin |
| POST /driver/rides/accept | legacy command JWT | Own current eligible offer; approved driver; recheck in worker |
| POST /driver/rides/reject | legacy command JWT | Own current offer; no arbitrary durable command |
| POST /driver/rides/arrive | legacy command JWT | Own active assignment; restricted suspended-trip continuation |
| POST /driver/rides/start | legacy command JWT | Same |
| POST /driver/rides/complete | legacy command JWT | Same |
| POST /driver/push-token | body driver_id | Own driver; push delivery remains unavailable |
| /metrics on API | public | Remove; private probe listener only |
| /livez, /readyz, /metrics on probe | internal network | Internal operational; deployment network isolation required |
| profiling listener | private configuration | Internal operational; preserve loopback validation |
| unknown routes | 404 | Default-deny authentication boundary; never public business fallback |

There are no public consumer API endpoints, shared ride reads, onboarding/approval/grant/admin HTTP endpoints, send-OTP or verify-OTP endpoints. Privileged operations remain unavailable through HTTP. New routes require explicit classification. HTTP method checks remain explicit.

## Evidence boundaries

Stage 8 reports establish historical performance only. Docker engine was unavailable at initial audit. Managed Firebase/mobile credentials are not assumed. Later executed checks and failures belong in the Stage 9 verification report.

Final safety review also confirmed the legacy GoOffline path could set BUSY supply OFFLINE during an active assignment and stop accepted GPS. Stage 9 adds an authoritative active-assignment check under the existing driver lock; no availability-intent protocol or ride cancellation was introduced.
