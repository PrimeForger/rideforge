# Stage 8.5A implementation plan

## Executive summary and confirmed defects

The audit found a fixed Hyderabad matching center, client-authoritative region strings, absent destination coordinates, no administrative polygons, no operational service areas, and no durable driver regional grants. The existing locality polygons are for locality/surge duties and cannot be repurposed as platform serviceability. See `stage_8_5a_audit_report.md` for the full flow and 25 audit answers.

## Geographic authority and minimal data model

- Keep H3/Redis for nearby-driver discovery only. Use the ride's persisted pickup for every matching attempt.
- Add a nullable WGS84 multipolygon boundary to existing `administrative_regions`; null means unconfigured. Use a GiST index. A point must resolve to exactly one configured administrative region using `ST_Covers`, including polygon edges. Zero or multiple matches fail closed.
- Add one `service_areas` table because no current table represents platform serviceability. It has a stable ID, reviewed WGS84 multipolygon, and DRAFT/ACTIVE/INACTIVE status. PostGIS resolves the configured covering polygon regardless of status; zero means no area and multiple matches fail closed. The separate service-area policy requires an active pickup area. An inactive destination area may be reached only through an explicit origin-to-administrative-region route. Service areas may cross administrative boundaries or contain several localities.
- Add one explicit origin-to-destination route-policy table because neither area status nor administrative identity answers whether a journey is supported. Default is no route. Rows explicitly authorize a supported destination area or an administrative region outside service coverage. There is no wildcard legal permission.
- Add one `driver_region_authorizations` table because driver status/location do not prove operating authorization. A reviewed active grant for each applicable endpoint administrative region is required for offer and acceptance. This is an operational grant, not a fabricated permit record. Unknown/revoked grants fail closed. Vehicle/permit-specific policies remain unavailable until approved data exists.
- Add destination latitude/longitude and resolved endpoint IDs to `rides`. The endpoint IDs preserve the geographic context selected at creation; current area, route, and driver-authorization status is rechecked before an offer and at acceptance. Keep pickup coordinates as the source for demand and locality/surge.

These are two new operational tables plus one grant table; existing `administrative_regions`, `localities`, and `rides` are extended. No geographic ownership, new service, regional worker affinity, or per-market infrastructure is introduced.

## Request, policy, and transaction semantics

Require finite in-range pickup and destination coordinates, including valid zero values. Ignore/remove client region fields as authority; if retained as hints, reject mismatches. Geographic lookup errors propagate as infrastructure failures, distinct from unsupported/ambiguous coordinates. Resolve administrative region and configured service-area boundaries server-side in PostGIS. Use `ST_Covers` with longitude as X and latitude as Y. Multiple covering areas or regions, including inactive/draft area overlaps, are ambiguous and rejected. The policy checks area status and explicit routes; no active pickup service area means unsupported. No default city or area is selected.

The route table governs pickup-area to destination-area/region operations. No configured active row means unsupported. A driver may be considered from any physical H3 cell if its durable authorizations cover the ride's required administrative regions. Each H3 ring's spatial result is batch-filtered before it consumes the candidate budget; GEO fallback filters its bounded result. The matching transaction locks the current area/route and rechecks each selected driver's grant before Redis reservation and offer insertion; acceptance rechecks independently of Redis while holding the ride lock. Revocation before acceptance rejects acceptance. An already accepted ride remains idempotent for its winning driver. Physical movement after an offer does not by itself revoke a durable grant; stale location remains governed by existing discovery freshness.

## Existing locality, migration, and performance

Keep `localities` as pricing/demand context. Exact locality polygon resolution can be added through its existing repository without changing its meaning; H3 mapping remains a derived acceleration. Demand projection continues using persisted pickup. Do not insert locality or service-area IDs into H3 keys or partition workers by market.

Use migration 000006 with valid/empty WGS84 checks and GiST indexes. The service-area index covers all statuses because boundary resolution does too. No market or grant rows are seeded. The migration is reversible on disposable databases; after new rides exist, production correction should move forward. Test fresh up/down/up against disposable PostGIS. Spatial resolution uses indexed bounding-box candidates and exact coverage. Candidate eligibility is a bounded batch per visited ring; offer and acceptance checks use indexed IDs. GEO fallback may miss an eligible driver beyond its bounded nearest-result set when many closer drivers lack grants. Measure query plans and overhead with two synthetic areas before making latency claims.

## Verification and rollout

Test invalid/missing/zero coordinates; points inside, outside, on edges, and in overlapping polygons; inactive areas; explicit same/cross-area routes; two separated areas; driver grants and revocation races; matching retries from persisted pickup; demand/surge continuity; and two API/two worker flow. Inject PostGIS/Redis/Kafka failures. Run unit, vet, coverage, race, migration, sqlc, and required-service tests where supported. Update the Stage 8.4 synthetic flow fixture to configure geography and grants. Docker became available during implementation; record completed real-service checks in the verification report.

Rollout requires reviewed authoritative geographic boundaries, active route policies, and real driver grants. Admin polygon and service-area changes need geometry validation and overlap review before activation. Deactivate incorrect areas/routes to fail closed; do not manually edit Redis H3 membership as a policy substitute. Roll back the migration only before new rides use the columns; otherwise use a forward correction. No Kasaragod/Kerala/Karnataka policy is seeded or implied. Vehicle classes, fare rules, legal permit evidence, and Stage 8.5B capacity work are outside this stage.
