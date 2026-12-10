# Stage 8.5B.2C repository audit

Date: 2026-12-06. Initial findings below describe the before-change implementation. Existing uncommitted B1/2A/2B changes and historical artifacts are preserved. The accepted plan has now been implemented; see the continuation and verification report for corrected behavior.

## Reproductions

`go test -ldflags='-linkmode=internal' -count=1 -v ./internal/application/dispatch/discovery/strategy -run 'Test(H3TwoRings|GeoStrategySaturated)'` passed as defect-characterization tests. GEO's existing test returns zero eligible candidates when fifty unauthorized IDs precede rank 51. The new H3 geometry test places points approximately 1.3 km north of pickup at three latitudes: one lies outside rings 0–1 at resolution eight despite being inside five kilometers. It demonstrates incomplete grid coverage, not an exact radius-to-ring conversion. Historical seed-212 evidence remains unchanged (one of two rides offered).

## Current paths

| Question | Actual source and finding |
| --- | --- |
| Resolution / pickup | config.go defaults H3_RESOLUTION=8; matching_engine.go supplies persisted pickup to H3Strategy.CenterCell. |
| Radius / attempts | Matching retry policy supplies RadiusKm and CandidateLimit. These do not configure H3 grid coverage. |
| Rings / cells | bootstrap/builders/candidate_searcher.go constructs adaptive profiles; H3_SEARCH_RING defaults one, dense MaxRing one. Cells default sparse150/normal80/dense30/default60. |
| Candidates / target / offers | SearchBudget.RemainingCandidates counts accepted filtered IDs, not raw Redis members; profiles can tighten the candidate limit. Offer batch selection is separate in matching_engine.go. |
| Budget resets | ConfigureLimits preserves spent ring/cell/candidate budgets; this safeguard should remain. |
| Repeated cells | RingStep can skip intermediate rings. Actual cell lists are charged before lookup without truncating to RemainingCells; a ring can overshoot the cell budget. |
| Repeated drivers | SearchState.Seen only tracks accepted IDs. Rejected IDs can be rechecked after movement into later cells. |
| Radius validation | RedisGeoRefiner calls GeoService.NearestDrivers, enforcing the Redis circle only after H3 accumulation. Outside-radius candidates can therefore consume the target before refinement. |
| Fallback | BuildCandidateSearcher selects H3 OR GEO. There is no combined insufficient-supply fallback in the composed implementation. |
| GEO limits | GEOSEARCH ASC COUNT applies before freshness and CandidateFilter authorization. It is neither offset pagination nor exhaustive retrieval. |
| Raw work | H3 GetDriversInCells loops SSCAN until enough freshness-valid IDs; stale raw members do not bound work. NearestDrivers calls FindNearbyDriversWithDistance with limit zero, retrieving the entire radius before intersecting input IDs. |
| Authorization | Matching's CandidateFilter calls one EligibleDrivers batch per callback; authorizations are rechecked transactionally before offers and acceptance. Spatial adapters must not interpret region policy. |
| Freshness | GEO checks ONLINE, timestamp, accepted/current session equality and heartbeat. H3 checks mapping plus ONLINE/session/freshness/heartbeat in Lua. Existing atomic updates and recovery fencing remain essential. |
| Errors / concurrency | Redis errors propagate; discovery is a moving observation, not a consistent global snapshot. PostgreSQL remains final authority. |
| Exhaustion / retry | Empty bounded results feed the existing durable matching outcome, five total attempts, persisted ten-second retries and 120-second deadline. Internal expansion must not create business generations. |
| Reservation | Unique owners and normal conflict continuation are already implemented. Preserve ranking, offer limits, owner cleanup and authoritative uniqueness. |
| Approximation | Current H3 ring coverage and bounded unordered cell membership are approximate; neither proves absence throughout the nominal radius. |

## Original verification gap (subsequently closed)

Dependency-backed reproduction, complete per-profile guarantees, explicit raw/transfer accounting and before/after runtime measurements are still required. The standalone test results above do not demonstrate authoritative rank-51 offer creation or corrected H3 coverage. This stage is not complete.

## Implementation continuation

The earlier verification warning describes the initial checkpoint, not the current implementation. Production now composes H3/GEO with shared finite accounting and accepted-location refinement before eligibility targets. Positive SRANDMEMBER COUNT replaces scan-until-valid lookup. GEO returns bounded raw nearest prefixes; overlapping transfers are charged and previously examined IDs are skipped before metadata/policy work. The whole-radius refinement query is removed. Density probes also receive the remaining cell allowance and count against spatial work. Repository queries, regional rules, ranking, authoritative offer/assignment transactions, location fencing and durable matching policy remain unchanged.

Real initial after-change fixtures assigned both mixed-distance rides and the GEO-only rank-51 ride, with no unauthorized offers. The full required-service suite, coverage and final integration-tagged Linux race suite passed; final runtime repetitions and exact measurements are recorded separately in the verification report. No correctness conclusion relies solely on the characterization tests.
