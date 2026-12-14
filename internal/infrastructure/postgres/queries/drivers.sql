-- name: DriverGetAvailableDrivers :many
SELECT id, status, lat, lng, status_revision FROM drivers WHERE status = 'ONLINE';

-- name: DriverListStatusPage :many
SELECT id, status, status_revision FROM drivers WHERE id > $1 ORDER BY id LIMIT $2;

-- name: DriverGetStatusRevision :one
SELECT status_revision FROM drivers WHERE id = $1;

-- name: DriverMarkOfflineIfOnlineTx :execrows
UPDATE drivers SET status = 'OFFLINE', status_revision = status_revision + 1
WHERE id = $1 AND status = 'ONLINE';

-- name: DriverGetAvailableDriversExcludingTx :many
SELECT id, status FROM drivers WHERE status = 'ONLINE'
	AND id NOT IN (
		SELECT driver_id FROM ride_driver_offers WHERE ride_id = $1
	)
	LIMIT 10;

-- name: DriverGetEligibleDriversTx :many
SELECT d.id, d.status,
	       d.acceptance_rate,
	       d.cancellation_rate,
		   d.timeout_rate,
	       d.rating,
	       d.completed_rides,
	       d.last_assigned_at,
	       d.lat,
	       d.lng
	FROM drivers d
	WHERE d.id = ANY($1)
	AND d.status = 'ONLINE'
	AND rideforge_driver_operational(d.id)
	AND NOT EXISTS (
		SELECT 1 FROM ride_driver_offers rdo
		WHERE rdo.ride_id = $2
		AND rdo.driver_id = d.id
	);

-- name: DriverGetByID :one
SELECT id, status, status_revision FROM drivers WHERE id=$1;

-- name: DriverGetByIDForUpdateTx :one
SELECT id, status, status_revision FROM drivers WHERE id=$1 FOR UPDATE;

-- name: DriverHasActiveAssignmentTx :one
SELECT EXISTS(SELECT 1 FROM rides WHERE driver_id=$1 AND status IN ('ACCEPTED','ARRIVED','STARTED'));

-- name: DriverGetByIDs :many
SELECT id, status FROM drivers WHERE id = ANY($1);

-- name: DriverSave :execrows
INSERT INTO drivers (id, status, lat, lng, status_revision)
	VALUES ($1, $2, $3, $4, 1)
	ON CONFLICT (id) DO UPDATE SET
	status = EXCLUDED.status,
	lat = EXCLUDED.lat,
	lng = EXCLUDED.lng,
	status_revision = drivers.status_revision + 1;

-- name: DriverInsertRideOfferTx :execrows
INSERT INTO ride_driver_offers (ride_id, driver_id, status, attempt, expires_at)
	SELECT $1, $2, $3, $4, LEAST(matching_deadline_at, clock_timestamp() + ($6::bigint * interval '1 millisecond')) FROM rides
	WHERE id = $1 AND status = 'MATCHING' AND dispatch_attempt = $5 AND matching_deadline_at > clock_timestamp()
	FOR UPDATE;

-- name: DriverAcceptPendingOfferTx :execrows
UPDATE ride_driver_offers AS offer
    SET status = 'ACCEPTED'
    WHERE offer.ride_id = $1 AND offer.driver_id = $2
      AND offer.status = 'OFFERED'
      AND offer.expires_at > clock_timestamp()
      AND offer.attempt = (SELECT dispatch_attempt FROM rides WHERE id = $1 AND matching_deadline_at > clock_timestamp());

-- name: DriverUpdatePendingOfferStatusTx :execrows
UPDATE ride_driver_offers
		SET status = $3
		WHERE ride_id = $1 AND driver_id = $2
		AND status = $4;

-- name: DriverCountRideAttemptsTx :one
SELECT COUNT(*) FROM ride_driver_offers WHERE ride_id = $1;

-- name: DriverUpdateOfferStatusTx :execrows
UPDATE ride_driver_offers
		SET status = $3
		WHERE ride_id = $1 AND driver_id = $2;

-- name: DriverGetActiveOfferDriversTx :many
SELECT driver_id
		FROM ride_driver_offers
		WHERE ride_id = $1
		AND driver_id <> $2
		AND status = 'OFFERED';

-- name: DriverExpireOtherOffersTx :execrows
UPDATE ride_driver_offers
		SET status = 'EXPIRED'
		WHERE ride_id = $1
		AND driver_id <> $2
		AND status = 'OFFERED';

-- name: DriverMarkDriverBusyTx :execrows
UPDATE drivers
		SET status = 'BUSY',
			status_revision = status_revision + 1,
			reserved_for_ride = NULL,
			reserved_at = NULL
		WHERE id = $1 AND status = 'ONLINE';

-- name: DriverLockerReserve :execrows
UPDATE drivers
		SET status = 'RESERVED',
			status_revision = status_revision + 1,
			reserved_for_ride = $2,
			reserved_at = NOW()
		WHERE id = $1 AND status = 'ONLINE';

-- name: DriverLockerRelease :execrows
UPDATE drivers
		SET status = 'ONLINE',
			status_revision = status_revision + 1,
			reserved_for_ride = NULL,
			reserved_at = NULL
		WHERE id = $1
		AND reserved_for_ride = $2
		AND status = 'RESERVED';

-- name: DriverLockerForceRelease :execrows
UPDATE drivers
		SET status = 'ONLINE',
			status_revision = status_revision + 1,
			reserved_for_ride = NULL,
			reserved_at = NULL
		WHERE id = $1
		AND status = 'RESERVED';
-- name: DriverSaveOfferReservationTx :execrows
UPDATE ride_driver_offers SET reservation_owner = $3 WHERE ride_id = $1 AND driver_id = $2 AND status = 'OFFERED';

-- name: DriverGetOfferReservationTx :one
SELECT COALESCE(reservation_owner, '00000000-0000-0000-0000-000000000000'::uuid) FROM ride_driver_offers WHERE ride_id = $1 AND driver_id = $2;
