# Code standards and architecture review — 2026-11-30

## Scope and baseline

Reviewed the shared uncommitted Stage 8 worktree against `AGENTS.md`, the module README rule, architecture guidance, and ADRs 0002, 0004, 0007, 0008, 0019, and the recent Stage 8 ADRs. Compared implementation with `HEAD` before attributing boundary problems to new work. This is a source and local-test review, not a production deployment audit.

## Corrections made

- Application services now receive the transaction manager through `ports.TransactionManager`; `EventRouter` also receives processed-event and driver-cache capabilities through interfaces, and unused geography/H3 constructor arguments were removed.
- Matching offer delivery, driver metrics, H3 ring expansion, H3 discovery, GEO discovery, and occupancy now depend on the capabilities they use instead of concrete Redis/H3 adapters. The Redis GEO adapter returns the small `ports.NearbyDriver` discovery result, which carries no authorization decision.
- Removed an unreferenced application idempotency implementation that issued raw SQL outside the repository layer and an unreferenced event-bus port that depended on the application package. Removed an unused Redis GEO distance method that measured a member against itself and returned a fabricated fallback distance.
- The driver repository's row-scanning methods now propagate `rows.Err()` instead of silently returning partial results. Updated affected module READMEs.

## Boundary findings still open

1. **Application to infrastructure dependencies.** Several production application files still directly import observability adapters; `location/driver_location_service.go` directly uses Redis and H3 adapter types, and `driver/driver_service.go` uses the Redis session type. These dependencies existed in `HEAD`; they prevent the documented strict application-to-port direction. Move location result/session and telemetry contracts behind small ports in a planned migration, with focused behavior tests and composition-root rewiring.
2. **SQL transactions in ports.** Repository and geography ports expose `*sql.Tx`. This also existed in `HEAD` and keeps the application coupled to SQL transaction representation. `ports.TransactionManager` removes the concrete PostgreSQL manager dependency but is transitional; an opaque transaction/unit-of-work contract needs a coordinated repository migration. Do not replace it piecemeal where atomic offer and outbox behavior could change.
3. **Driver repository cohesion.** `DriverRepository` owns driver status and ride-offer/matching-attempt persistence. The current uncommitted work extends this pre-existing shape. A later extraction into an offer/matching repository would improve ownership, but must preserve ride-row locking, generation fencing, conditional updates, and transaction sharing. This review leaves those tested authority paths in place.
4. **Review limits.** Broad integration and deployment behavior from Stages 8.1–8.5A is documented in the corresponding verification reports. This review did not re-run live PostgreSQL, Kafka, Redis, PostGIS, or multi-process scenarios.

## Geographic guardrail check

`GeoStrategy` and the Redis GEO adapter provide nearby IDs only. `PostGISResolver` resolves configured administrative and service-area polygons. `ServiceAreaPolicyRepository` checks operational area/route support. `DriverAuthorizationRepository` checks durable driver-region grants. `MatchingEngine` filters candidates through the authorization port and rechecks a grant inside the offer transaction; ride creation and acceptance have their own geography and policy checks. Matching contains no hardcoded market branch. These responsibilities remain separate, though the policy implementation lives in a PostgreSQL adapter because it queries authoritative configuration.

## Verification

- `gofmt` on touched Go files and `git diff --check`: pass.
- `go test -ldflags='-linkmode=internal' ./...`: pass with a workspace-local `GOCACHE`.
- `go vet ./...`: pass with a workspace-local `GOCACHE`.
- `go test -ldflags='-linkmode=internal' -cover ./...`: pass. Coverage is low in several orchestration and adapter packages; this command does not prove integration behavior.
- `go test -race` on Windows could not link `runtime/race` with the required internal-linker workaround. Docker daemon was unavailable, so Linux race testing was not rerun.
