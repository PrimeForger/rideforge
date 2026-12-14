# Identity orchestration

## Purpose

Resolve verified external credentials into RideForge accounts, with bounded provider and GPS evidence.

## Public Interface

`Service`, `NewService`, `Authenticate`, `Bootstrap`, `VerifyFresh`, `SetTelemetry`, `SetBootstrapLimiter`.

## Dependencies

`internal/ports`, `golang.org/x/sync/singleflight`, standard context/crypto/sync/time packages.

## Invariants & Gotchas

No Firebase types or I/O implementations. Provider evidence is keyed by the verified issuer/subject/authentication-time digest and lasts at most 45 seconds from check start, GPS account evidence fifteen seconds, each map at most 10,000 entries. At most 32 verifier operations run concurrently. Fresh checks cannot reuse ordinary cached status. Failed checks never extend validity. Internal revisions cannot decrease. Durable business operations recheck PostgreSQL separately. Initialize telemetry before serving requests.

## Human-Approval Required

YES: identity policy, revocation bounds and production acceptance changes. Stage 9 implementation is user-authorized.

## Related ADRs

ADR-0023, ADR-0019, ADR-0021.

## Known Issues / Tech Debt

Managed-provider quota/latency and mobile behavior require staging evidence. Caches are process-local; no correctness dependency on Pub/Sub.

Concurrent stale dependency failures cannot erase a newer provider-denial tombstone; coalesced cache readers also honor denied evidence.
