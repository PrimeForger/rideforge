# Stage 8.3C repository audit

## Confirmed execution paths

PostgreSQL `drivers.status_revision` is incremented on business transitions in `driver_repository.go`; `DriverCache.ApplyStatus` projects it to a Redis driver hash and removes spatial supply on a newer revision. Authenticated HTTP and WebSocket updates share `DriverLocationService.ProcessLocation`; its Redis Lua script checks the current location-session key and sequence before updating accepted location metadata, H3, GEO and heartbeat. H3 and GEO discovery filter stale or ineligible members. PostgreSQL matching and acceptance remain final assignment authority.

Ride `version` increments on versioned PostgreSQL updates. `EventRouter` sends `ride.requested` and `ride.accepted` to demand projection after its authoritative event handling. Stage 7 demand used a per-ride cell pointer, per-cell ZSET and cell registry; counts came from membership rather than an independent counter. Occupancy and surge consume cell demand through Redis reads. The outbox and Kafka consumer preserve retryable event delivery, but Redis and PostgreSQL are not one atomic commit.

## Defects found before implementation

1. `H3RecoveryService` loaded every PostgreSQL ONLINE driver, read every Redis online ID, and could choose historical PostgreSQL coordinates. Its guards stopped many stale writes but could not repair H3/GEO orphans when the online set or mapping was missing. An Redis cache read failure was logged and recovery continued from PostgreSQL coordinates.
2. H3 and GEO repair were two separate Redis mutations. A new accepted update between them could leave a mixed projection; the guards compared coordinates and revision but not the exact expected session and sequence. Same-coordinate sequence changes were not fenced.
3. Driver status recovery from PostgreSQL ONLINE projected the driver into `drivers:online` before fresh GPS existed. The heartbeat recovery worker scans that set and marks members without a heartbeat OFFLINE, so Redis loss could cause a false PostgreSQL status transition.
4. Demand recovery read all active rides and all cells, then replaced whole-cell membership with a snapshot. A new live ride could be deleted, a terminal ride could be reintroduced, and two workers could overwrite one another. Old event projection trusted payload coordinates rather than current ride state. Active and terminal updates lacked a common ride-version fence.
5. Both reconciliation workers had process-local overlap guards but no bounded database/Redis page, per-run deadline, or startup pass. Local guards did not coordinate independent processes.

## Existing safeguards reused

Stage 8.3B's authenticated location session, accepted sequence, heartbeat, status revision, atomic normal location update, and PostgreSQL assignment guards remain. Stage 8.2's outbox and Kafka retry behavior remains. Demand continues to use ride membership as its count source. No schema migration or new distributed lease was needed.

## Resulting authority boundaries and limits

PostgreSQL status/ride versions fence Redis projection writes only after newer revisions have reached Redis. A PostgreSQL commit can precede its Redis projection; discovery can briefly see old supply, but assignment checks in PostgreSQL reject an ineligible driver. Redis loss removes location evidence: status and ride demand can recover from PostgreSQL, while drivers require fresh authenticated GPS. Redis and PostgreSQL scans are paged and periodic; a change behind a cursor may wait for the next full pass. A tombstone lasts twice the demand TTL, longer than a configured recovery deadline; arbitrarily paused external callers beyond that TTL are outside the fence guarantee. Redis Cluster multi-slot execution remains unsupported.
