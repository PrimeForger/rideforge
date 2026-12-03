# Stage 8.3C implementation plan

## Executive summary and audit

PostgreSQL owns driver status/revision and ride state/version. Redis owns only accepted, session-fenced live location evidence and derived spatial/demand indexes. The present H3 recovery loads every online driver and may select historical PostgreSQL coordinates; its Redis guards prevent many unsafe writes but it cannot repair orphan members and its scans are unbounded. Redis restart loses trusted GPS evidence. The present demand rebuild loads every active ride, snapshots every cell, then replaces each entire cell; a concurrent ride event or second rebuild can be erased. Demand events currently project payloads without checking current PostgreSQL ride state. The local worker running flags prevent overlap only within one process.

Stage 8.3B already supplies atomic authenticated location updates, status revisions, heartbeat/freshness filtering in discovery, and PostgreSQL assignment guards. These must be reused.

## Data flow and authority matrix

| State | Authority | Recovery rule |
| --- | --- | --- |
| Driver status and revision | PostgreSQL `drivers` | Page by ID; apply only newer revision to Redis. |
| Accepted GPS session, sequence, time and coordinates | Redis authenticated location script | Never reconstruct from PostgreSQL coordinates. Missing metadata means excluded supply. |
| Online set, H3 mapping/membership, GEO | Redis projections | Repair only while the exact accepted snapshot and session remain valid. Prune orphan members incrementally. |
| Ride status, pickup and version | PostgreSQL `rides` | Project one ride/version at a time. |
| Ride demand membership/count | Redis derived projection | Version-fenced per-ride membership and bounded orphan pruning. |

## Invariants and implementation

1. Recovery reads a bounded PostgreSQL page with keyset pagination. It never holds a database transaction across Redis I/O. Duplicate workers may read the same page.
2. A Redis status revision larger than the snapshot rejects the repair. A newly projected ONLINE revision clears old spatial data; an equal revision preserves valid GPS. Missing location evidence never creates discoverability. An old PostgreSQL snapshot before a newly committed BUSY/OFFLINE transition can temporarily remain visible until its status projection or the next recovery pass; PostgreSQL assignment is still final authority.
3. For ONLINE drivers, use only accepted Redis hash coordinates, active location session key, heartbeat and freshness. The repair script checks exact revision, session, sequence, coordinates, status and server time atomically before touching H3/GEO. It does not extend heartbeat or accepted-location time. An older repair cannot undo a new location update, even if coordinates repeat.
4. Incrementally scan online, H3 and GEO members with cursor/batch limits and atomically remove entries that fail eligibility/mapping checks. Redis SCAN is eventually convergent under concurrent changes; periodic passes retry interrupted work. No geographic lease is needed because operations are conditional and idempotent.
5. Demand projection obtains the current PostgreSQL ride record for events and recovery. A per-ride Redis version fence atomically adds or removes membership, preserving a short-lived terminal tombstone. Active membership is a set/zset member, not an independent incrementing counter. A stale snapshot or delayed event cannot override a newer applied ride version. Recovery pages active rides and incrementally scans existing Redis demand members for terminal/missing rides. Two workers may overlap. The remaining PostgreSQL-to-Redis propagation window is temporary and repaired by replay or periodic scan.
6. Demand reads prune expired entries. Hot-cell and surge projections consume the resulting Redis count; during Redis outage they fail or degrade according to existing callers. Recovery must not claim an authoritative surge value until it succeeds.

## Scheduling, cost, and failure behavior

Keep current workers in the API process for now. Add configurable batch size and per-run deadline, run once on startup and each configured interval. Each invocation processes bounded PostgreSQL pages until the deadline or a full PostgreSQL pass, advancing one Redis scan page per database page and preserving cursors across interrupted runs. Dependency failures return errors. Redis restart is safe: PostgreSQL status and demand can be repopulated, but drivers require a new authenticated location update. Redis and PostgreSQL outages surface in logs/low-cardinality recovery metrics and are retried on later ticks. No new migration is needed because driver `status_revision` and ride `version` already exist. Recovery queries live in repository adapters and do not change sqlc query files.

## Test matrix

Real Redis/PostgreSQL integration tests cover restart, missing and orphan spatial members, expired heartbeat, stale status revision, old accepted location versus new sequence/session, duplicate workers, ride create/terminal races, duplicate event replay, interrupted batch, and dependency failure. Kafka replay tests run if the event path changes. Full Go tests, coverage, vet, Linux race, migration and workflow checks follow. Verify final Redis state and PostgreSQL authority separately. Record actual commands and any unavailable dependency in the verification report.

## Scope, deployment and rollback

No Stage 8.4 role split, new leases, region ownership, surge redesign, or historical GPS restoration. Old binaries use whole-cell demand replacement and are incompatible with the new versioned demand protocol; drain them before deploying the new binary. A rollback requires draining new workers and clearing derived demand keys before an old binary resumes. Redis spatial data can be discarded safely, with fresh authenticated GPS required afterward. Existing data is prelaunch only; no legacy compatibility protocol is added.
