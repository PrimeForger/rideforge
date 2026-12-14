# Dependency Injection & Composition Root (`internal/bootstrap`)

## Purpose

Serves as the application's single composition root, instantiating database connections, Redis clients, Kafka producers, repositories, application services, and background workers.

## Public Interface

`BuildIdentity(ctx, db, limiter)` constructs API identity verification; `NewSessionSecurityObserver(db)` supplies bounded session security auditing.
`Container` exposes the instance UUID, offer route subscriber, driver session registry, PostgreSQL offer reader, and delivery telemetry to the API composition root.


`Container` struct (including `OfferExpirationWorker`, locality and surge policy repositories/services, policy snapshot, refresh worker, and surge calculator), `NewContainer() (*Container, error)`.

## Dependencies

Imports all `internal/ports`, `internal/application`, `internal/infrastructure/*`, and `internal/config` packages.

## Invariants & Gotchas

`NewSessionSecurityObserver` wires PostgreSQL audit and bounded-label metrics for credential expiry, authorization revocation and unavailable session verification. API sockets close before a bounded best-effort audit write; durable status/approval/grant changes have transactional database audit records.


`BuildIdentity(ctx, db, limiter)` initializes one official Firebase verifier and optional App Check adapter per API, with PostgreSQL identity mapping and bounded telemetry. Worker bootstrap does not initialize Firebase. Production API startup uses explicit Firebase project configuration; the historical DRIVER_WS_JWT_SECRET requirement is superseded. Transactional business authorizers are wired in the composition root.

Stage 8.4 exposes PostgreSQL and Redis handles to the role runtime for probes and coordinated close. `NewContainer` validates runtime configuration and applies bounded PostgreSQL pool settings. Paged H3 and demand reconciliation are started only by worker roles and can overlap across workers; Redis version and snapshot checks provide correctness without a process owner.
The composition root gives the driver cache the connection and heartbeat TTLs, wires one location service for HTTP and WebSocket, and configures GEO discovery freshness from the H3 driver-cell TTL. PostgreSQL driver status revisions are projected through the event router and completion path.
The composition root wires distinct PostGIS boundary resolution, service-area route policy, and driver-region authorization adapters into ride creation, matching, and acceptance. H3 and Redis remain spatial discovery adapters and carry no service-area authority.
The API role requires explicit Firebase configuration and initializes its verifier once. The container wires a PostgreSQL offer reader, Redis session registry and Pub/Sub bus, a per-process offer subscriber, and an unavailable push adapter. The subscriber starts before the API listener accepts driver sockets. Workers do not start a socket listener or route subscriber.


This is the ONLY package in the repository permitted to wire concrete infrastructure adapters to application services and ports. PostgreSQL connects through the required `DATABASE_URL` runtime setting; an unset value fails startup without logging credentials. The startup ping uses the configured database connection timeout. The PostgreSQL-backed offer expiration worker receives the deadline repository, transaction manager, outbox, and Redis reservation adapter. The per-process surge policy snapshot is refreshed on a configured interval and expires at its configured maximum staleness; PostgreSQL remains authoritative.

Stage 8.5B.3 readiness contract:

RideService receives DriverRepository for transactional assigned lifecycle commands. Existing repository/pool/process-role wiring is retained. Main owns the optional private profiling listener and its shutdown; ordinary startup keeps profiling disabled.

## Human-Approval Required

Yes. Changing container bindings alters dependency graphs, lifecycle management, and transactional boundary wiring.

## Related ADRs

ADR-0002 (Architecture Style), ADR-0004 (Domain-Driven Design), ADR-0019 (Data Consistency and Transaction Boundaries).

## Known Issues / Tech Debt

Both roles currently construct one shared dependency graph; role selection controls which listeners and loops start. Smaller role-specific constructors may reduce unused allocations later.
