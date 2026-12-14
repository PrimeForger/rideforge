# Redis Real-Time State & Cache Adapters (`internal/infrastructure/redis`)

## Purpose
Manages transient real-time state in Redis: driver location indexes, atomic distributed locks, and membership-based cell demand.

## Public Interface

`NewAbuseLimiter`, `AbuseLimiter.Allow` implement shared atomic bounded-window API quotas with hashed trusted keys.
`DriverSessionRegistry` owns compare-and-refresh/delete routing hints; `OfferDeliveryTelemetry` records generation-scoped transport observations.
`RegisterConnection` atomically installs the socket and initial location owner on the two existing keys. Registration compares an immutable observed predecessor; stale transport command replays cannot overwrite a newer owner. An idempotent current-socket replay does not replace an independent HTTP location owner. Concurrent losing registrations fail and require a fresh connection. Refresh and removal remain owner-fenced. These multi-key operations assume standalone Redis. API processes using old unconditional registration must be drained during rollout.

`Client`, `DriverLocker`, `DriverCache`, `GeoService`, `H3DriverIndex`, `H3DensityProvider`, `CellDemandStore`, `CellOccupancyStore`, `EventBus`.
`GeoService.FindNearbyDriversWithDistance` returns `ports.NearbyDriver` values for the discovery port.

## Dependencies
`github.com/redis/go-redis/v9`, `internal/ports`, `internal/infrastructure/redis/scripts`.

## Invariants & Gotchas

`AbuseLimiter`, `NewAbuseLimiter` and `Allow` provide atomic fixed-window distributed limits with one-second I/O deadlines and digest-only keys under rf:abuse:v1. Redis is never an authority for accounts, approval or grants. Existing socket/location atomic registration and replacement scripts are unchanged.


The shared client enables go-redis `ContextTimeoutEnabled`: caller deadlines also
bound socket reads/writes, including discovery's existing two-second budget.
Without a caller deadline, the driver's configured/default socket timeouts still
apply. This does not introduce a global matching timeout or change retry counts.
The disposable integration test `TestClientSocketHonorsCallerDeadline` uses finite
CLIENT PAUSE ALL; never run it against shared or live Redis.
Driver reservation `Reserve` returns `false, nil` for a normal Redis NX miss; execution failures remain errors and unexpected replies fail closed. Its owner UUID is a unique acquisition token, not a ride UUID. Release compares that exact owner atomically, protecting reacquisitions even for the same ride. New offers persist the token; abandoned locks expire through TTL. Runtime offline events never force-delete an unknown owner.
`NewClient` pings Redis with a five-second startup deadline and closes the client on failure, so role startup cannot hang indefinitely on an unavailable Redis endpoint.

Driver WebSocket presence uses `driver:session:<driver UUID>` with process and session UUID plus TTL. Lua compare-and-refresh/delete prevents an old socket from extending or deleting a newer session. `offer:delivery:<ride>:<driver>:<generation>` contains telemetry only; it never authorizes acceptance or expiration. Redis Pub/Sub routing is ephemeral, and PostgreSQL reconnect recovery covers missed instructions.
Location ordering uses a separate `driver:location_session:<id>` key. `DriverCache.ApplyLocation` validates that session and its sequence in the same standalone-Redis Lua execution that writes GEO, H3, location metadata, and heartbeat. `ApplyStatus` rejects older PostgreSQL status revisions and removes discoverable supply atomically. Recovery repair checks status revision, accepted coordinates, accepted session/sequence, heartbeat, and freshness. H3 discovery prunes stale cell members; GEO discovery filters expired or ineligible projections. The H3 mapping is retained until movement or status removal so a still-live shared cell set cannot hide an old membership. These multi-key scripts do not support Redis Cluster cross-slot execution.

Redis is used for transient real-time state only (never ground-truth persistence). Offer expiration is owned by PostgreSQL; Redis reservations are cleaned up after the database transition. Demand uses a versioned per-ride hash, per-cell ZSET, active-ride registry, and cell registry. One Lua script atomically compares ride versions and changes membership; terminal tombstones last twice the demand TTL. A PostgreSQL recovery pass pages active rides and scans Redis active members. The live-online set is populated only by an accepted authenticated location or a repair with still-valid evidence, avoiding false heartbeat recovery after Redis data loss. H3/GEO repair checks exact session and sequence and sweeps orphan members incrementally. The multi-key scripts assume one shared standalone Redis deployment. Occupancy Lua reads use `EVAL` in pipelines so reads work after script-cache loss, and command errors are returned instead of zero counts.

Stage 8.5B.2C adds `H3DriverIndex.CellMembers` (positive SRANDMEMBER COUNT, raw sample) and `GeoService.NearbyDriverIDs` (GEOSEARCH ASC COUNT, raw nearest prefix). Neither implies exhaustive supply. `NearestDrivers` now validates only the supplied bounded IDs using one read-only Lua script over accepted hashes, current sessions, sequence, heartbeat, ONLINE state and Redis-clock freshness; spherical distance is checked before returning the sorted valid subset. No whole-radius refinement query remains. `GetDriversInCells` remains used by location/occupancy callers, now bounded by raw members rather than accepted results; zero limit defaults to 200, with hard 2000-ID cap and 150-cell cap. Redis scripts/errors propagate. GEO COUNT bounds result members, not internal search computation; SRANDMEMBER bounds members, not bytes or absolute server CPU. Existing index keys, location clients and reconciliation need no migration/reindex.

Stage 8.5B.3 readiness contract:

BUSY location packets are accepted by the same atomic mutation, retaining location/session/sequence/heartbeat while removing GEO, H3 and online supply. OFFLINE rejects. Revision-fenced ONLINE after completion removes heartbeat and does not synthesize spatial position; the next valid packet restores supply. Existing recovery requires the exact current fresh accepted session/sequence. Coordinate metadata is tracking evidence, not an availability grant.

## Human-Approval Required
Yes. Modifying distributed locks or Lua script invocations directly affects driver concurrency safety.

## Related ADRs
ADR-0009 (Redis for Real-Time State), ADR-0010 (Driver Location Storage Strategy).

## Known Issues / Tech Debt
Standalone Redis instance; Redis Cluster configuration will be introduced under high load.
