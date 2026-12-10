-- Read-only oracle for fresh synthetic capacity fixtures with unchanged policy.
-- Current grants/routes are checked, not reconstructed historical authorization.
BEGIN READ ONLY;
SET LOCAL statement_timeout = '10s';
SELECT json_build_object(
  'observed_at',clock_timestamp(),
  'ride_states',(SELECT json_object_agg(status,n) FROM (SELECT status,count(*) n FROM rides GROUP BY status) s),
  'conflicting_active_drivers',(SELECT count(*) FROM (SELECT driver_id FROM rides WHERE status IN ('ACCEPTED','ARRIVED','STARTED') GROUP BY driver_id HAVING count(*)>1) c),
  'busy_without_assignment',(SELECT count(*) FROM drivers d WHERE d.status='BUSY' AND NOT EXISTS(SELECT 1 FROM rides r WHERE r.driver_id=d.id AND r.status IN ('ACCEPTED','ARRIVED','STARTED'))),
  'over_budget',(SELECT count(*) FROM rides WHERE dispatch_attempt>matching_max_attempts),
  'unauthorized_offers',(SELECT count(*) FROM ride_driver_offers o JOIN rides r ON r.id=o.ride_id WHERE NOT EXISTS(SELECT 1 FROM driver_region_authorizations a WHERE a.driver_id=o.driver_id AND a.administrative_region_id=r.pickup_administrative_region_id AND a.active) OR NOT EXISTS(SELECT 1 FROM driver_region_authorizations a WHERE a.driver_id=o.driver_id AND a.administrative_region_id=r.destination_administrative_region_id AND a.active)),
  'invalid_routes',(SELECT count(*) FROM rides r WHERE NOT EXISTS(SELECT 1 FROM service_area_routes s WHERE s.origin_area_id=r.pickup_service_area_id AND s.destination_area_id=r.destination_service_area_id AND s.active)),
  'offers_beyond_deadline',(SELECT count(*) FROM ride_driver_offers o JOIN rides r ON r.id=o.ride_id WHERE o.expires_at>r.matching_deadline_at),
  'stale_active_offers',(SELECT count(*) FROM ride_driver_offers o JOIN rides r ON r.id=o.ride_id WHERE o.status='OFFERED' AND (o.attempt<>r.dispatch_attempt OR r.status NOT IN ('REQUESTED','MATCHING'))),
  'missing_reservation_owners',(SELECT count(*) FROM ride_driver_offers WHERE reservation_owner IS NULL OR reservation_owner='00000000-0000-0000-0000-000000000000'::uuid),
  'pending_outbox',(SELECT count(*) FROM outbox_events WHERE NOT published),
  'processed_markers',(SELECT count(*) FROM processed_events),
  'relations',(SELECT json_agg(row_to_json(t)) FROM (SELECT relname,pg_relation_size(oid) heap_bytes,pg_indexes_size(oid) index_bytes,pg_total_relation_size(oid) total_bytes FROM pg_class WHERE relname IN ('rides','ride_driver_offers','outbox_events','processed_events','drivers')) t)
);
COMMIT;
