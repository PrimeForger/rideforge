-- name: OfferGetEligible :one
SELECT o.ride_id, o.driver_id, o.attempt, o.expires_at
FROM ride_driver_offers o
JOIN rides r ON r.id = o.ride_id
WHERE o.ride_id = $1 AND o.driver_id = $2
  AND rideforge_driver_operational(o.driver_id)
  AND o.status = 'OFFERED' AND o.expires_at > clock_timestamp()
  AND r.status = 'MATCHING' AND r.driver_id IS NULL AND r.matching_deadline_at > clock_timestamp()
  AND r.dispatch_attempt = o.attempt;

-- name: OfferListEligible :many
SELECT o.ride_id, o.driver_id, o.attempt, o.expires_at
FROM ride_driver_offers o
JOIN rides r ON r.id = o.ride_id
WHERE o.driver_id = $1
  AND rideforge_driver_operational(o.driver_id)
  AND o.status = 'OFFERED' AND o.expires_at > clock_timestamp()
  AND r.status = 'MATCHING' AND r.driver_id IS NULL AND r.matching_deadline_at > clock_timestamp()
  AND r.dispatch_attempt = o.attempt
ORDER BY o.expires_at, o.ride_id
LIMIT $2;

-- name: OfferListEligiblePage :many
SELECT o.ride_id, o.driver_id, o.attempt, o.expires_at
FROM ride_driver_offers o
JOIN rides r ON r.id = o.ride_id
WHERE o.status = 'OFFERED' AND o.expires_at > clock_timestamp()
  AND rideforge_driver_operational(o.driver_id)
  AND r.status = 'MATCHING' AND r.driver_id IS NULL
  AND r.matching_deadline_at > clock_timestamp() AND r.dispatch_attempt = o.attempt
  AND (o.ride_id, o.driver_id) > (sqlc.arg(after_ride_id)::uuid, sqlc.arg(after_driver_id)::uuid)
ORDER BY o.ride_id, o.driver_id
LIMIT sqlc.arg(batch_limit);
