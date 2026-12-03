# Redis Lua Scripts (`internal/infrastructure/redis/scripts`)

## Purpose
Contains embedded atomic Lua scripts executed on Redis for concurrency-critical driver and demand-projection operations.

## Public Interface
`UpdateDriverCellScript`, `RemoveDriverCellScript`, `DecodeDriverCellScriptResult`, demand scripts, and driver lock scripts. The live location and status scripts reside in the parent Redis adapter.

## Dependencies
`github.com/redis/go-redis/v9`.

## Invariants & Gotchas
Stage 8.3C demand projection compares PostgreSQL ride versions in Redis before changing per-ride H3 membership. Spatial repair checks the exact accepted session/sequence snapshot and does not refresh GPS timestamps or heartbeats. These multi-key scripts require one standalone Redis logical deployment.
Lua scripts run atomically on the Redis single thread. Demand reconciliation is bounded to one H3 cell per invocation and corrects membership and pointers atomically.
`UpdateDriverCellScript` is recovery-only: it checks the projected status revision, accepted coordinates, session/sequence, heartbeat, and freshness before repair. It retains the driver-to-cell mapping until removal or movement and repairs same-cell membership if the cell set expired.

## Human-Approval Required
Yes. Controls atomic driver locks, cell membership index updates, offer acknowledgments, and ride-demand projection consistency.

## Related ADRs
ADR-0009 (Redis for Real-Time State), ADR-0020 (Idempotency Strategy).

## Known Issues / Tech Debt
None.
