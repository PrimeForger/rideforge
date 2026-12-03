# Stage 8.3C local verification report

**Date:** 2026-11-22. **Outcome:** complete and locally verified for the stated prelaunch scope. Remote GitHub Actions did not run in this session.

## Environment and exact checks

Windows host Go 1.25.3 used a workspace-local Go cache and `-ldflags='-linkmode=internal'` because the host MinGW linker cannot link the race runtime. Linux race checks used `golang:1.25.3`. Disposable services: PostGIS PostgreSQL 15.13, Redis 7.4.4, and Kafka 7.5.0. The test database was migrated through 000011; Stage 8.3C adds no migration.

| Check | Result |
| --- | --- |
| `go test -tags integration -cover -vet=off -ldflags='-linkmode=internal' -count=1 -timeout=300s ./...` with required PostgreSQL, Redis, and Kafka addresses | Passed. Includes dispatch/assignment, offer expiration, outbox, Kafka consumer, offer routing/reconnect, location ordering, H3 discovery, demand, occupancy, hot cells, and surge. Demand application coverage 49.1%, location 76.7%, Redis 41.7%, PostgreSQL 30.1%; these are package statement figures, not a project-wide threshold. |
| `go test -race -tags integration -count=1 -timeout=300s ./...` in Linux with required PostgreSQL and Redis | Passed; Kafka broker tests were run separately on Windows. |
| `go vet ./...` | Passed. |
| Pinned `sqlc/sqlc:1.30.0 generate` twice, comparing generated-file SHA-256 hashes | Passed with no second-run drift. Recovery's keyset queries are in repository adapters; query source files were otherwise unchanged apart from whitespace cleanup. |
| `rhysd/actionlint:1.7.7` on PostgreSQL and Kafka workflows | Passed. |
| `git -c core.autocrlf=false -c core.whitespace=cr-at-eol diff --check` | Passed after trimming two trailing spaces. |

## Failure and concurrency evidence

An initial full tagged coverage attempt failed because the test harness set `REDIS_TEST_ADDR` but omitted the separate existing `RIDEFORGE_TEST_REDIS_ADDR` required by other packages; the rerun with both passed. An intermediate Linux race run exposed a cursor bug that delayed a newly changed PostgreSQL status while a Redis sweep continued. The recovery continuation logic was corrected, its focused race test passed, and the full tagged race suite was rerun. The phased restart test is intentionally skipped by ordinary package runs and was executed explicitly in its prepare/verify phases around the disposable Redis data-loss restart.

- Real Redis tests used two independent clients. A lower ride version could not move or resurrect demand after a newer active/terminal projection. Duplicate projections kept one ZSET member. Concurrent updates for 64 rides produced exactly 64 and then zero members.
- Redis spatial repair restored missing H3 and GEO entries from an accepted snapshot. An old sequence, replaced session, or BUSY status rejected repair. H3 and GEO discovery excluded an obsolete session before the new session supplied fresh GPS. Orphan H3/GEO members were pruned by bounded scans.
- Real PostgreSQL/Redis tests ran two independently instantiated recovery workers against the same stores. Separate test-binary subprocesses overlapped recovery; simulated worker exits before and after mutation were retried successfully with one demand contribution.
- PostgreSQL ONLINE status reconstructed after Redis loss without GEO, H3, or live-online membership. A fresh registered location enabled repair; a later BUSY revision removed supply and rejected an older ONLINE projection.
- A two-process restart test prepared durable PostgreSQL and Redis state, cleared only the disposable Redis container, restarted it, then verified in another process: old location session absent, driver still undiscoverable, ride demand rebuilt from PostgreSQL. A normal Redis restart preserved its RDB snapshot as expected; the loss-of-state assertion was therefore exercised with explicit data loss before restart.
- A closed Redis client after a successful PostgreSQL read returned an error and left demand empty; retry with a healthy Redis client restored it. A closed PostgreSQL handle returned an error before projection.
- Kafka consumer and outbox broker regressions passed against the disposable Kafka broker. Demand event projection reads current PostgreSQL ride state, so delayed event payload coordinates are not authority.

## Execution cost and limits

Recovery uses UUID keyset pages and Redis cursor pages, default size 100, maximum 1000. Each worker runs at startup and each configured interval (default 300 seconds), continuing PostgreSQL pages until a complete pass or its configured deadline (default 20 seconds). Each PostgreSQL page also advances one bounded Redis sweep page; Redis sweep cursors may span multiple scheduled runs. Local cursors survive a failed pass within a process; a process restart repeats idempotent work from zero. The small local integration cases completed in seconds, but they are not throughput or p95 capacity measurements.

PostgreSQL and Redis cannot commit atomically. Between a PostgreSQL BUSY/OFFLINE commit and its Redis projection, stale discovery may briefly return a candidate; PostgreSQL assignment validation rejects it. Redis-only orphan demand with a lost active registry can remain visible until its ZSET score reaches the demand TTL and a demand read prunes it. A terminal tombstone lasts twice the demand TTL; recovery calls are deadline-bounded, but an unrelated caller paused beyond the tombstone TTL is not protected by the Redis fence. Large scans may span intervals. Full production readiness, Redis Cluster support, mobile push, and Stage 8.4 process-role separation are outside this stage.

## Deployment and rollback

Set `H3_RECONCILIATION_BATCH_SIZE`, `H3_RECONCILIATION_DEADLINE_SECONDS`, `DEMAND_RECONCILIATION_BATCH_SIZE`, and `DEMAND_RECONCILIATION_DEADLINE_SECONDS` only if defaults are unsuitable. Existing reconciliation interval settings remain. Drain old binaries before deploying this demand protocol: old whole-cell writers are incompatible with the versioned per-ride hash. Since the service has no live data, clear only derived demand keys during the drain. Rollback likewise requires draining new writers and clearing derived demand keys before an old binary runs. Driver location must be re-established by authenticated clients after Redis data loss; never seed GPS from historical PostgreSQL coordinates. Monitor `projection_recovery_runs_total`, `projection_recovery_records_total`, and `projection_recovery_duration_seconds` with projection/outcome labels, plus worker error logs.
