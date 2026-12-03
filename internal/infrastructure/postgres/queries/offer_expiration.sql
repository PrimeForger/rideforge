-- name: OfferFindDue :many
SELECT ride_id, driver_id
FROM ride_driver_offers
WHERE status = 'OFFERED'
  AND expires_at <= clock_timestamp()
ORDER BY expires_at ASC, ride_id, driver_id
LIMIT $1;

-- name: OfferCountDue :one
SELECT COUNT(*)
FROM ride_driver_offers
WHERE status = 'OFFERED'
  AND expires_at <= clock_timestamp();

-- name: OfferLockRide :one
SELECT status, dispatch_attempt
FROM rides WHERE id = $1 FOR UPDATE;

-- name: OfferExpireDue :one
UPDATE ride_driver_offers
SET status = 'TIMEOUT'
WHERE ride_id = $1 AND driver_id = $2 AND status = 'OFFERED'
  AND expires_at <= clock_timestamp()
RETURNING attempt, expires_at;

-- name: OfferHasPendingRideOffers :one
SELECT EXISTS (
    SELECT 1 FROM ride_driver_offers
    WHERE ride_id = $1 AND status = 'OFFERED'
);
