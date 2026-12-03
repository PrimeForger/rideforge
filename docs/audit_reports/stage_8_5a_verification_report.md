# Stage 8.5A verification report — 2026-11-27

## Verdict

**Complete, locally verified with synthetic geography.** The real-market rollout is disabled until reviewed polygon data, supported routes, and driver grants are configured. No production market, legal permission, or route-level jurisdiction check is inferred from the synthetic tests. Remote CI and production deployment have not run.

## Implementation and authority review

| Decision | Implementation and final review result |
| --- | --- |
| Nearby drivers | Redis H3 ring search and bounded GEO fallback use the ride's persisted pickup. They carry no region ownership or service permission. The matching engine contains no market name or regional branch. |
| Covering boundaries | `PostGISResolver.ResolveTx` uses WGS84 `ST_Covers` and the GiST bounding-box candidate for administrative regions and all configured service-area polygons, regardless of area status. Zero/multiple administrative matches and multiple area matches fail closed. It makes no status or route decision. |
| Supported operation | `ServiceAreaPolicyRepository.ValidateRouteTx` separately checks current polygon identity, active pickup status, destination area status, and an explicit active origin-to-area or origin-to-region route under PostgreSQL share locks. An inactive destination area requires an explicit region route. |
| Driver authorization | `DriverAuthorizationRepository` batch-filters discovered driver IDs by durable active grants for both endpoint regions, then checks one driver under transaction locks before offer and again at acceptance. GPS presence does not grant permission. |
| Authoritative outcome | Ride creation persists resolved endpoint IDs, coordinates, and outbox event atomically. Matching holds the ride transaction while rechecking policy and grants before reservation/offer; acceptance independently rechecks them before assignment commit. Existing matching-generation and assignment constraints remain active. |

This review confirms the requested separation: H3/Redis discovery, PostGIS resolution, service-area policy, driver eligibility, and PostgreSQL transaction authority. The new tables are limited to operational areas, explicit routes, and driver grants because existing administrative regions and localities cannot represent those decisions. An unused prelaunch request-ride path that bypassed authoritative geographic creation, its README, an unused ride events file, and the hardcoded region policy were removed after reference search. No active call site or replacement behavior was removed.

## Verified behavior

- Real PostGIS tests covered valid zero coordinates, WGS84 longitude/X order, region and area interiors, shared edges, missing coverage, overlapping polygons, inactive area pickup and destination, explicit area/region routes, deactivation, grants, and revocation. Polygon ambiguity is rejected for any configured area status. Inactive destination coverage can use an explicitly approved region route; inactive pickup coverage cannot create a ride.
- HTTP tests covered missing, malformed, nonfinite, and out-of-range coordinates, client-supplied region fields, unsupported geography, and infrastructure errors. An unsupported pickup created no ride. Ride retries read stored pickup and endpoint IDs rather than event payload coordinates or a fixed city.
- H3 search tested an unauthorized nearby candidate at the center and an eligible driver in a neighboring ring; filtering occurs before the candidate budget is consumed. GEO fallback was exercised with required grant filtering. Final PostgreSQL offers and assignments, rather than candidate lists alone, were checked.
- Real acceptance tests rejected a revoked driver grant and a deactivated route while an offer was outstanding. A concurrent grant revocation waited for the acceptance share lock and took effect after the accepted transaction committed.
- The tagged `TestStage85TwoMarkets` ran against two APIs and two workers with shared PostgreSQL/PostGIS, Redis, and Redpanda. Concurrent rides in two separated synthetic areas received cross-process WebSocket offers and were accepted. A nearby unauthorized driver received no authoritative offer; one eligible driver occupied the adjacent H3 ring. The test checked PostgreSQL offer/assignment and pickup-based Redis demand, terminal demand removal, and unsupported-request rejection. It passed after the final image rebuild and index alignment in 16.34 seconds. An earlier run passed with the GEO fallback override; workers were restored to H3 afterward.
- Controlled PostGIS outage during ride creation returned HTTP 503. After restart, the rejected rider had zero persisted rides. Existing Kafka broker tests and the real end-to-end outbox path passed with required dependencies. The Stage 8.4 real-service regression flow passed again after final index alignment (9.35 seconds; ride to cross-API offer 5.636 seconds). Worker restart and re-run did not require region ownership transfer.

## Checks executed

All Go commands used the repository-local Go build cache and the Windows linker flag `-ldflags='-linkmode=internal'` where applicable. Required-service tests used `RIDEFORGE_REQUIRE_POSTGRES_TESTS=1`, `RIDEFORGE_REQUIRE_REDIS_TESTS=1`, and `RIDEFORGE_REQUIRE_KAFKA_TESTS=1` with disposable endpoints. Tagged four-process tests used `RIDEFORGE_REQUIRE_STAGE84_TESTS=1`. No credential value is recorded here.

| Check | Result |
| --- | --- |
| `gofmt` on changed Go files | Passed. |
| `go test -ldflags='-linkmode=internal' ./internal/infrastructure/postgres -run 'TestGeographicResolutionRoutesAndDriverGrantsAgainstPostGIS|TestAcceptanceRechecksRevokedGrantAndChangedAreaRoute|TestDriverGrantRevocationWaitsForAcceptedRideCommit' -count=1 -v` | All three real PostGIS tests passed. |
| `go test -ldflags='-linkmode=internal' -cover ./... -count=1` with required PostgreSQL, Redis, Kafka flags | Passed across all packages; PostgreSQL package coverage 32.4%. This is a dependency-backed, non-tagged full suite. |
| `go test -tags=integration -ldflags='-linkmode=internal' -p 1 -cover ./... -count=1` with required PostgreSQL, Redis, Kafka, and Stage 8.4 topology flags | Passed across all packages against the final source and four-process stack; PostgreSQL package coverage 36.2%, Redis package coverage 41.8%. |
| `go vet ./...` | Passed after final source edits. |
| `docker build --target test-race --tag rideforge-stage85-race .` | Passed; the Docker target runs Linux `go test -race ./...` without external test dependencies. This is a unit race run, not a dependency-backed race run. |
| `go test -tags=integration -ldflags='-linkmode=internal' ./cmd/api -run '^TestStage8(4RealAPIWorkerOfferFlow|5TwoMarkets)$' -count=1 -v` against final four-process images | Both Stage 8.4 regression and Stage 8.5A multi-market flow passed. |
| Compose validation and role health | `docker compose config --quiet` passed; two APIs and two workers healthy after final rebuild. |
| Migration 000001–000012 `up`, 000012 `down`/`up` | Passed on a fresh disposable PostGIS database after the final index revision. Earlier full-chain `down`/`up` and 000012 `down`/`up` also passed on a separate disposable database. |
| Pinned `sqlc/sqlc:1.30.0 generate` in a disposable copy | Passed; all 12 generated Go file hashes matched the repository. |
| `git diff --check` | Passed. No workflow file changed, so workflow lint was not applicable. |

Dependencies used locally: PostgreSQL 15.13, PostGIS 3.5.2, Redis 7.4.4, Redpanda 24.3.10, Go 1.25.3 Linux test image, Docker 28.4.0, migrate 4.18.3, and sqlc 1.30.0. The four-process run used the Stage 8.4 disposable Compose topology; synthetic geographic rows were test fixtures, not production configuration.

## Query plan and cost observations

On the fresh database, a rolled-back two-polygon fixture with `SET LOCAL enable_seqscan=off` showed `Index Scan using idx_service_areas_boundary` followed by exact `ST_Covers`; `EXPLAIN (ANALYZE, BUFFERS)` reported 1.189 ms execution for that one synthetic query. The forced plan proves index usability, not planner choice or representative p95 latency. The full two-market ride-to-offer timing depends on Kafka, outbox polling, WebSocket routing, and test scheduling. Stage 8.5B must measure load and transaction duration. The policy adds indexed status and route reads and driver grant reads before authoritative outcomes; no production overhead claim is made.

## Deployment, recovery, and limits

Apply migration 000012 before rolling API/worker binaries, then deploy compatible binaries together because new ride requests require both endpoint coordinates and all new rides require resolved geography. Configure reviewed administrative polygons, nonoverlapping service-area polygons, explicit active routes, and active driver-region grants. No real market is seeded. Missing or ambiguous geography rejects the request; database failure produces 503. A revoked route or grant blocks a pending offer's acceptance. See `docs/runbooks/stage_8_5a_geographic_configuration.md` for configuration and rollback.

The GEO fallback still fetches one bounded nearest result before filtering, so closer unauthorized drivers can fill that result and hide a farther eligible driver. H3 per-ring filtering avoids that candidate-budget effect. Endpoint checks do not prove route-level legal compliance; vehicle/permit evidence and actual market policies require separate reviewed data. Locality/surge remains the existing derived H3 projection of authoritative locality polygons; this stage does not redesign surge. Redis outage during matching and driver movement across a boundary during active discovery were not separately injected after the final status/index separation; prior Stage 8.4 Redis recovery and the final full required-service integration suite passed. Remote CI has not run.
