-- name: RideInsertTx :execrows
INSERT INTO rides (id, rider_id, driver_id, pickup_latitude, pickup_longitude, status, version, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: RideInsertWithGeographyTx :execrows
INSERT INTO rides (id, rider_id, driver_id, pickup_latitude, pickup_longitude,
    destination_latitude, destination_longitude, pickup_administrative_region_id,
    destination_administrative_region_id, pickup_service_area_id, destination_service_area_id,
    status, version, created_at, updated_at)
VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15);

-- name: RideListActivePage :many
SELECT id, rider_id, driver_id, pickup_latitude, pickup_longitude, status, version, created_at, updated_at
FROM rides WHERE status IN ('REQUESTED', 'MATCHING') AND id > $1 ORDER BY id LIMIT $2;

-- name: RideUpdateVersionedTx :execrows
UPDATE rides
	SET driver_id = $1,
		pickup_latitude = $2,
		pickup_longitude = $3,
		status = $4,
		version = version + 1,
		updated_at = $5
	WHERE id = $6 AND version = $7;

-- name: RideLockMatchingAttemptTx :one
SELECT status, dispatch_attempt, matching_max_attempts, matching_deadline_at <= clock_timestamp() AS expired FROM rides WHERE id = $1 FOR UPDATE;

-- name: RideMatchingPolicyTx :one
SELECT matching_max_attempts, matching_retry_interval_ms, matching_deadline_at <= clock_timestamp() AS expired FROM rides WHERE id=$1;

-- name: RideFailMatchingTx :execrows
UPDATE rides SET status = 'MATCHING_FAILED', version = version + 1, updated_at = clock_timestamp()
WHERE id = $1 AND status = 'MATCHING' AND dispatch_attempt = $2
AND NOT EXISTS (SELECT 1 FROM ride_driver_offers WHERE ride_id = $1 AND status = 'OFFERED');

-- name: RideHasPendingOffersTx :one
SELECT EXISTS (
	SELECT 1 FROM ride_driver_offers WHERE ride_id = $1 AND status = 'OFFERED'
);

-- name: RideIncrementMatchingAttemptTx :one
UPDATE rides
	SET dispatch_attempt = dispatch_attempt + 1,
		version = version + 1,
		updated_at = NOW()
	WHERE id = $1 AND status = 'MATCHING'
RETURNING dispatch_attempt;

-- name: RideGetByID :one
SELECT id, rider_id, driver_id, pickup_latitude, pickup_longitude, status, version, created_at, updated_at
	FROM rides WHERE id = $1;

-- name: RideGetByIDTx :one
SELECT id, rider_id, driver_id, pickup_latitude, pickup_longitude, status, version, created_at, updated_at
	FROM rides WHERE id = $1;

-- name: RideGetByIDForUpdateTx :one
SELECT id, rider_id, driver_id, pickup_latitude, pickup_longitude, status, version, created_at, updated_at
	FROM rides WHERE id = $1 FOR UPDATE;

-- name: RideGetActiveRides :many
SELECT id, rider_id, driver_id, pickup_latitude, pickup_longitude, status, version, created_at, updated_at
	FROM rides
	WHERE status IN ('REQUESTED', 'MATCHING');
