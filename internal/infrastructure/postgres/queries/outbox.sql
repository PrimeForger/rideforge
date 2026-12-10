-- name: OutboxInsert :execrows
INSERT INTO outbox_events (id, aggregate_id, event_type, payload, created_at, published, processed_at, next_attempt_at)
	VALUES ($1, $2, $3, $4, $5, $6, $7, clock_timestamp() + ($8::bigint * interval '1 millisecond'));

-- name: OutboxLockAggregate :exec
SELECT pg_advisory_xact_lock(hashtextextended($1::text, 0));

-- name: OutboxClaimNext :one
WITH candidate AS (
    SELECT e.id, e.claim_token IS NOT NULL AS recovered,
           GREATEST(0, EXTRACT(EPOCH FROM clock_timestamp()-e.next_attempt_at))::double precision AS due_age
    FROM outbox_events e
    WHERE e.published = false
      AND e.next_attempt_at <= clock_timestamp()
      AND (e.claim_token IS NULL OR e.claimed_until <= clock_timestamp())
      AND NOT EXISTS (
          SELECT 1 FROM outbox_events earlier
          WHERE earlier.aggregate_id = e.aggregate_id
            AND earlier.publication_order < e.publication_order
            AND earlier.published = false
      )
    ORDER BY e.publication_order
    LIMIT 1
    FOR UPDATE OF e SKIP LOCKED
)
UPDATE outbox_events e
SET claim_token = $1,
    claimed_until = clock_timestamp() + interval '30 seconds',
    attempt_count = attempt_count + 1
FROM candidate
WHERE e.id = candidate.id
RETURNING e.id, e.aggregate_id, e.event_type, e.payload, e.created_at,
          e.publication_order, e.claim_token, e.claimed_until, e.attempt_count,
          candidate.recovered, candidate.due_age;

-- name: OutboxMarkPublished :execrows
UPDATE outbox_events
SET published = true, processed_at = clock_timestamp(),
    claim_token = NULL, claimed_until = NULL
WHERE id = $1 AND claim_token = $2 AND published = false
  AND claimed_until > clock_timestamp();

-- name: OutboxReleaseFailed :execrows
UPDATE outbox_events
SET claim_token = NULL, claimed_until = NULL,
    next_attempt_at = clock_timestamp() + ($3::bigint * interval '1 millisecond')
WHERE id = $1 AND claim_token = $2 AND published = false
  AND claimed_until > clock_timestamp();

-- name: OutboxBacklogStats :one
SELECT COUNT(*), COALESCE(EXTRACT(EPOCH FROM clock_timestamp() - MIN(created_at)), 0)::double precision,
 COUNT(*) FILTER (WHERE next_attempt_at<=clock_timestamp() AND (claim_token IS NULL OR claimed_until<=clock_timestamp())
 AND NOT EXISTS (SELECT 1 FROM outbox_events prior WHERE prior.aggregate_id=e.aggregate_id AND prior.publication_order<e.publication_order AND NOT prior.published)),
 COALESCE(EXTRACT(EPOCH FROM clock_timestamp()-MIN(next_attempt_at) FILTER (WHERE next_attempt_at<=clock_timestamp() AND (claim_token IS NULL OR claimed_until<=clock_timestamp())
 AND NOT EXISTS (SELECT 1 FROM outbox_events prior WHERE prior.aggregate_id=e.aggregate_id AND prior.publication_order<e.publication_order AND NOT prior.published))),0)::double precision
FROM outbox_events e WHERE published = false;
