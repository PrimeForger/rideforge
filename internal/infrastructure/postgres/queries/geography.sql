-- name: GeographyCoveringRegions :many
SELECT id FROM administrative_regions
WHERE boundary && ST_SetSRID(ST_MakePoint(sqlc.arg(longitude)::double precision, sqlc.arg(latitude)::double precision), 4326)
  AND ST_Covers(boundary, ST_SetSRID(ST_MakePoint(sqlc.arg(longitude)::double precision, sqlc.arg(latitude)::double precision), 4326))
ORDER BY id LIMIT 2 FOR SHARE;

-- name: GeographyCoveringServiceAreas :many
SELECT id FROM service_areas
WHERE boundary && ST_SetSRID(ST_MakePoint(sqlc.arg(longitude)::double precision, sqlc.arg(latitude)::double precision), 4326)
  AND ST_Covers(boundary, ST_SetSRID(ST_MakePoint(sqlc.arg(longitude)::double precision, sqlc.arg(latitude)::double precision), 4326))
ORDER BY id LIMIT 2 FOR SHARE;

-- name: GeographyGetRide :one
SELECT pickup_latitude, pickup_longitude, destination_latitude, destination_longitude,
       pickup_administrative_region_id, destination_administrative_region_id,
       pickup_service_area_id, destination_service_area_id
FROM rides WHERE id = $1;

-- name: GeographyGetServiceAreaStatus :one
SELECT status FROM service_areas WHERE id = $1 FOR SHARE;

-- name: GeographyGetActiveRoute :one
SELECT id FROM service_area_routes WHERE origin_area_id = $1 AND active
  AND (($2::uuid IS NOT NULL AND destination_area_id = $2)
    OR ($2::uuid IS NULL AND destination_region_id = $3)) FOR SHARE;

-- name: GeographyGetEligibleDriverIDs :many
SELECT driver_id FROM driver_region_authorizations
WHERE driver_id = ANY(sqlc.arg(driver_ids)::uuid[]) AND active
  AND rideforge_driver_operational(driver_id)
  AND administrative_region_id = ANY(sqlc.arg(region_ids)::uuid[])
GROUP BY driver_id HAVING count(DISTINCT administrative_region_id) = sqlc.arg(required_region_count)::bigint;

-- name: GeographyGetDriverAuthorizedRegions :many
SELECT administrative_region_id FROM driver_region_authorizations
WHERE driver_id = sqlc.arg(driver_id) AND active AND administrative_region_id = ANY(sqlc.arg(region_ids)::uuid[]) FOR SHARE;
