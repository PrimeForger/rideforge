-- Reverse the Stage 8 prelaunch schema baseline on a disposable database.

ALTER TABLE rides
    DROP CONSTRAINT rides_destination_longitude_valid,
    DROP CONSTRAINT rides_destination_coordinates_valid,
    DROP COLUMN destination_service_area_id,
    DROP COLUMN pickup_service_area_id,
    DROP COLUMN destination_administrative_region_id,
    DROP COLUMN pickup_administrative_region_id,
    DROP COLUMN destination_longitude,
    DROP COLUMN destination_latitude;
DROP TABLE driver_region_authorizations;
DROP TABLE service_area_routes;
DROP TABLE service_areas;
DROP INDEX idx_administrative_regions_boundary;
ALTER TABLE administrative_regions
    DROP CONSTRAINT administrative_regions_boundary_valid,
    DROP COLUMN boundary;

ALTER TABLE drivers DROP COLUMN status_revision;

DROP INDEX IF EXISTS idx_ride_offers_driver_pending;

DROP INDEX IF EXISTS idx_outbox_pending_aggregate_order;
DROP INDEX IF EXISTS idx_outbox_pending_order;
CREATE INDEX idx_outbox_unpublished ON outbox_events(published);

ALTER TABLE outbox_events
    DROP CONSTRAINT IF EXISTS chk_outbox_claim_pair,
    DROP CONSTRAINT IF EXISTS uq_outbox_publication_order,
    DROP COLUMN IF EXISTS next_attempt_at,
    DROP COLUMN IF EXISTS attempt_count,
    DROP COLUMN IF EXISTS claimed_until,
    DROP COLUMN IF EXISTS claim_token,
    DROP COLUMN IF EXISTS publication_order,
    ALTER COLUMN published DROP NOT NULL;

DROP INDEX IF EXISTS idx_ride_offers_due;

ALTER TABLE ride_driver_offers
    DROP COLUMN IF EXISTS expires_at;

DROP INDEX idx_rides_one_active_assignment_per_driver;

ALTER TABLE rides
	DROP COLUMN dispatch_attempt;
