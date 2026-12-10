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
UPDATE ride_driver_offers AS o
SET status = 'TIMEOUT'
WHERE o.ride_id = $1 AND o.driver_id = $2 AND o.status = 'OFFERED'
  AND o.expires_at <= clock_timestamp()
RETURNING o.attempt, o.expires_at, COALESCE(o.reservation_owner, '00000000-0000-0000-0000-000000000000'::uuid),
 (SELECT r.matching_retry_interval_ms FROM rides r WHERE r.id=o.ride_id);

-- name: OfferHasPendingRideOffers :one
SELECT EXISTS (
    SELECT 1 FROM ride_driver_offers
    WHERE ride_id = $1 AND status = 'OFFERED'
);
-- name: OfferFindMatchingDeadlines :many
SELECT id FROM rides WHERE status IN ('REQUESTED','MATCHING') AND matching_deadline_at <= clock_timestamp()
ORDER BY matching_deadline_at, id LIMIT $1;

-- name: OfferExpireMatchingDeadline :execrows
UPDATE rides SET status='MATCHING_FAILED', version=version+1, updated_at=clock_timestamp()
WHERE id=$1 AND status IN ('REQUESTED','MATCHING') AND driver_id IS NULL AND matching_deadline_at <= clock_timestamp();

-- name: OfferExpireDeadlineOffers :execrows
UPDATE ride_driver_offers SET status='EXPIRED' WHERE ride_id=$1 AND status='OFFERED';
