# Redis Real-Time State & Cache Adapters (`internal/infrastructure/redis`)

## Purpose
Manages transient real-time state in Redis: driver location indexes, atomic distributed locks, and membership-based cell demand.

## Public Interface
`DriverSessionRegistry` owns compare-and-refresh/delete routing hints; `OfferDeliveryTelemetry` records generation-scoped transport observations.

`Client`, `DriverLocker`, `DriverCache`, `GeoService`, `H3DriverIndex`, `H3DensityProvider`, `CellDemandStore`, `CellOccupancyStore`, `EventBus`.
`GeoService.FindNearbyDriversWithDistance` returns `ports.NearbyDriver` values for the discovery port.

## Dependencies
`github.com/redis/go-redis/v9`, `internal/ports`, `internal/infrastructure/redis/scripts`.

## Invariants & Gotchas
`NewClient` pings Redis with a five-second startup deadline and closes the client on failure, so role startup cannot hang indefinitely on an unavailable Redis endpoint.

Driver WebSocket presence uses `driver:session:<driver UUID>` with process and session UUID plus TTL. Lua compare-and-refresh/delete prevents an old socket from extending or deleting a newer session. `offer:delivery:<ride>:<driver>:<generation>` contains telemetry only; it never authorizes acceptance or expiration. Redis Pub/Sub routing is ephemeral, and PostgreSQL reconnect recovery covers missed instructions.
Location ordering uses a separate `driver:location_session:<id>` key. `DriverCache.ApplyLocation` validates that session and its sequence in the same standalone-Redis Lua execution that writes GEO, H3, location metadata, and heartbeat. `ApplyStatus` rejects older PostgreSQL status revisions and removes discoverable supply atomically. Recovery repair checks status revision, accepted coordinates, accepted session/sequence, heartbeat, and freshness. H3 discovery prunes stale cell members; GEO discovery filters expired or ineligible projections. The H3 mapping is retained until movement or status removal so a still-live shared cell set cannot hide an old membership. These multi-key scripts do not support Redis Cluster cross-slot execution.

Redis is used for transient real-time state only (never ground-truth persistence). Offer expiration is owned by PostgreSQL; Redis reservations are cleaned up after the database transition. Demand uses a versioned per-ride hash, per-cell ZSET, active-ride registry, and cell registry. One Lua script atomically compares ride versions and changes membership; terminal tombstones last twice the demand TTL. A PostgreSQL recovery pass pages active rides and scans Redis active members. The live-online set is populated only by an accepted authenticated location or a repair with still-valid evidence, avoiding false heartbeat recovery after Redis data loss. H3/GEO repair checks exact session and sequence and sweeps orphan members incrementally. The multi-key scripts assume one shared standalone Redis deployment. Occupancy Lua reads use `EVAL` in pipelines so reads work after script-cache loss, and command errors are returned instead of zero counts.

## Human-Approval Required
Yes. Modifying distributed locks or Lua script invocations directly affects driver concurrency safety.

## Related ADRs
ADR-0009 (Redis for Real-Time State), ADR-0010 (Driver Location Storage Strategy).

## Known Issues / Tech Debt
Standalone Redis instance; Redis Cluster configuration will be introduced under high load.
