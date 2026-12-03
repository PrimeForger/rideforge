-- name: OfferGetEligible :one
SELECT o.ride_id, o.driver_id, o.attempt, o.expires_at
FROM ride_driver_offers o
JOIN rides r ON r.id = o.ride_id
WHERE o.ride_id = $1 AND o.driver_id = $2
  AND o.status = 'OFFERED' AND o.expires_at > clock_timestamp()
  AND r.status = 'MATCHING' AND r.driver_id IS NULL
  AND r.dispatch_attempt = o.attempt;

-- name: OfferListEligible :many
SELECT o.ride_id, o.driver_id, o.attempt, o.expires_at
FROM ride_driver_offers o
JOIN rides r ON r.id = o.ride_id
WHERE o.driver_id = $1
  AND o.status = 'OFFERED' AND o.expires_at > clock_timestamp()
  AND r.status = 'MATCHING' AND r.driver_id IS NULL
  AND r.dispatch_attempt = o.attempt
ORDER BY o.expires_at, o.ride_id
LIMIT $2;
