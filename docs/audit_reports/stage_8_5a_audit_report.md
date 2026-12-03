# Stage 8.5A repository audit

## Current flow and authority

`RideHandler.CreateRide` accepts pickup coordinates and two client region strings. `CreateRideRequest.ValidatePickup` checks the pickup, but there is no destination coordinate. `RideService.CreateRide` passes the client strings to `region.IsRideAllowed`, which rejects only the two hardcoded Kerala/Karnataka directions and permits unknown strings. It inserts a ride with pickup only and writes a `ride.requested` outbox event. `EventRouter` starts matching and later retries by ride ID. `MatchingEngine.HandleMatchingStarted` claims a PostgreSQL matching generation, then searches around hardcoded `(17.3850, 78.4867)`, not the ride. H3/Redis and GEO return nearby candidates. The candidate pipeline loads Redis driver details, filters availability and prior offers, ranks, then the engine reserves and inserts an offer. Acceptance locks the ride and checks offer deadline, generation, and driver status, but does not check regional authorization.

`administrative_regions` has an identifier and name but no polygon. `localities.boundary` is a valid WGS84 multipolygon with a GiST index, associated with one administrative region; its derived H3-cell mapping supports locality/surge lookup. There is no operational service-area table or driver operating authorization. Redis H3 cells can cross a boundary, as expected for geographic discovery. Demand projection reads current PostgreSQL ride pickup coordinates, not event coordinates. Surge uses locality H3 lookup; no locality ID is persisted on rides.

## Historical findings and audit answers

| # | Confirmed answer |
| --- | --- |
| 1–2 | Matching uses hardcoded Hyderabad coordinates; the production path has a default-city defect. |
| 3 | Client region strings determine the current ride validation outcome. |
| 4–5 | Unsupported pickup/destination is not represented or rejected by geometry. Destination coordinates are absent. |
| 6 | Unknown region strings are allowed by the current hardcoded rule. Inactive/ambiguous areas cannot be represented. |
| 7 | Administrative boundaries have no PostGIS geometry. |
| 8 | Locality polygons are used to derive H3 coverage; active locality lookup uses the derived cell mapping, not an exact point-in-polygon query. |
| 9–11 | Locality, administrative region, and operational service area are not separate in the current schema; operational areas do not exist. |
| 12–13 | Operational overlap and polygon-edge semantics are unspecified. |
| 14–16 | Existing locality geometry uses SRID 4326, X=longitude/Y=latitude, and a GiST boundary index. |
| 17 | H3 rings can cross boundaries; there is no policy filter afterward. |
| 18 | Current pipeline checks driver details, status and prior offer, then ranks; no regional check. |
| 19–20 | Drivers have durable status but no regional/permit authorization; offer creation does not check it. |
| 21 | ONLINE location updates are not restricted to supported areas; that must not imply authorization. |
| 22 | Acceptance checks offer/ride/driver state but no regional authorization. |
| 23 | Delayed matching events carry a ride ID; the fixed search center makes persisted pickup irrelevant. |
| 24 | Demand reads persisted pickup; surge resolves a locality from pickup H3; neither uses client region strings. |
| 25 | Actual market boundaries, route permissions, driver grants, vehicle/permit evidence, and out-of-area destination policy require reviewed business data. |

## Material constraints

The repository has no approved production geographic polygons or driver permit records. The technical mechanism can be implemented with inactive/empty configuration and synthetic tests, but no real market can be declared enabled. Existing Stage 8.4 integration fixtures use the old pickup-only request contract and needed updating. Docker was unavailable at the initial audit, then became accessible; actual dependency-backed results are recorded in the Stage 8.5A verification report.
