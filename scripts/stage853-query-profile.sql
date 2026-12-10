-- Run only against the disposable profiling database after CREATE EXTENSION.
-- No raw SQL text or parameters leave PostgreSQL. Query IDs are diagnostic IDs,
-- not unbounded Prometheus labels. LIMIT bounds result size.
SELECT json_agg(x) FROM (
 SELECT queryid::text,
 CASE WHEN query ILIKE '%outbox%' THEN 'outbox'
      WHEN query ILIKE '%ride_driver_offers%' THEN 'offers'
      WHEN query ILIKE '%driver_region_authorizations%' THEN 'authorization'
      WHEN query ILIKE '%rides%' THEN 'rides'
      WHEN query ILIKE '%drivers%' THEN 'drivers'
      ELSE 'other' END AS category,
 calls, total_exec_time, mean_exec_time, max_exec_time, rows,
 shared_blks_hit,shared_blks_read,shared_blks_dirtied,temp_blks_read,temp_blks_written,
 blk_read_time,blk_write_time
 FROM pg_stat_statements WHERE dbid=(SELECT oid FROM pg_database WHERE datname=current_database())
 ORDER BY total_exec_time DESC LIMIT 20
) x;
