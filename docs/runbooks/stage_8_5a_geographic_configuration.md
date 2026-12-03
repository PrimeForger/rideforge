# Stage 8.5A geographic configuration

## Authority and prerequisites

Apply migration `000006` before starting the Stage 8.5A API or workers. No market, boundary, route, or driver grant is seeded. Obtain appropriately licensed, reviewed WGS84 multipolygons and business approval for each route and driver grant. The technical grant is an operational decision, not evidence of a legal permit. Endpoint checks do not establish compliance along the traveled route.

H3/Redis discovers nearby drivers from the persisted pickup. PostGIS resolves polygons. Active `service_areas` and `service_area_routes` decide whether a ride operation is supported. `driver_region_authorizations` governs each driver. PostgreSQL offer and acceptance transactions recheck the route and grants. Locality polygons and derived H3 cells continue to serve surge and demand; they do not authorize rides.

## Configure and validate

1. Insert or update `countries` and `administrative_regions`. Set `administrative_regions.boundary` to a valid, nonempty `geometry(MultiPolygon,4326)`. Longitude is X; latitude is Y. A null boundary means unconfigured.
2. Insert a reviewed `service_areas` polygon with `status='DRAFT'`. Validate geometry with `ST_IsValid`, `ST_IsEmpty`, `ST_SRID`, and representative `ST_Covers` point queries. Review adjacent edges and overlap with every configured area, including draft and inactive areas. Exact shared edges and overlapping polygons are deliberately rejected at ride creation as ambiguous regardless of status.
3. Insert explicit `service_area_routes` with `active=false`. An origin is always an operational area. A destination is either another area or an administrative region outside active area coverage. Review the endpoint pair, vehicle/service constraints not yet represented, and legal/business approval. Set `active=true` only after review. A destination inside an active area requires the area route; a region route is for destinations outside active coverage.
4. Activate the service area only after its boundary and routes are reviewed. Create a per-driver, per-administrative-region row in `driver_region_authorizations`, initially inactive. Activate only approved grants. Drivers need active grants for both endpoint regions when they differ.
5. In a disposable environment, request rides at representative interior, exterior, edge, and overlap coordinates. Check the created ride's persisted endpoint IDs, outbox record, matching pickup, offer, and acceptance. Run the PostGIS integration test with `RIDEFORGE_REQUIRE_POSTGRES_TESTS=1`. Run the two-API/two-worker flow with two separated synthetic areas before activating a new real market.

Do not paste unreviewed real-market coordinates into migration files or use rectangular test fixtures as production coverage. Do not derive grants from a driver's GPS location or client-provided region string.

## Disable and recover

Set `service_area_routes.active=false` to stop new matching and acceptance for a specific operation. Set `service_areas.status='INACTIVE'` to stop pickups in that area; current ride attempts with changed coverage fail closed. Set a driver's grant `active=false` to prevent new offers and acceptance; already committed acceptance remains idempotent for its winning driver. Keep these changes in PostgreSQL and allow existing transaction locks to serialize concurrent decisions. Do not edit Redis H3 membership as a policy substitute.

If a polygon is wrong, deactivate the area or route, review a corrected geometry, and reactivate after edge/overlap checks. Existing rides retain the originally resolved IDs; current policy is revalidated before offer and acceptance. Deactivating a destination area can switch validation to an explicitly active origin-to-region route, so review those routes when disabling coverage. For production schema correction, use a forward migration. Run the `000006` down migration only on disposable or otherwise proven-empty prelaunch databases.

Monitor HTTP 422 geographic rejections, 503 geographic failures, matching failures, offer/acceptance outcomes, PostgreSQL query latency, and Kafka/outbox backlog. Existing metrics have no per-region labels. Regional legal and vehicle-specific decisions remain separate approved data work.
