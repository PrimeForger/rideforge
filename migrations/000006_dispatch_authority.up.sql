-- Stage 8 prelaunch schema baseline: dispatch, offers, outbox, driver revisions, and geography.

ALTER TABLE rides
	ADD COLUMN dispatch_attempt INT NOT NULL DEFAULT 0;

CREATE UNIQUE INDEX idx_rides_one_active_assignment_per_driver
	ON rides (driver_id)
	WHERE driver_id IS NOT NULL AND status IN ('ACCEPTED', 'ARRIVED', 'STARTED');

ALTER TABLE ride_driver_offers
    ADD COLUMN expires_at TIMESTAMPTZ NOT NULL;

CREATE INDEX idx_ride_offers_due
    ON ride_driver_offers (expires_at ASC, ride_id, driver_id)
    WHERE status = 'OFFERED';

-- Existing pending rows have no reliable commit-order position. Require a
-- coordinated publisher drain rather than inventing an order during backfill.
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM outbox_events WHERE published IS DISTINCT FROM TRUE) THEN
        RAISE EXCEPTION 'drain pending outbox events before migration 000006';
    END IF;
END $$;

ALTER TABLE outbox_events
    ALTER COLUMN published SET NOT NULL,
    ADD COLUMN publication_order BIGINT GENERATED ALWAYS AS IDENTITY,
    ADD COLUMN claim_token UUID,
    ADD COLUMN claimed_until TIMESTAMPTZ,
    ADD COLUMN attempt_count INT NOT NULL DEFAULT 0,
    ADD COLUMN next_attempt_at TIMESTAMPTZ NOT NULL DEFAULT '-infinity',
    ADD CONSTRAINT uq_outbox_publication_order UNIQUE (publication_order),
    ADD CONSTRAINT chk_outbox_claim_pair CHECK ((claim_token IS NULL) = (claimed_until IS NULL));

DROP INDEX idx_outbox_unpublished;
CREATE INDEX idx_outbox_pending_order ON outbox_events (publication_order)
    WHERE published = false;
CREATE INDEX idx_outbox_pending_aggregate_order ON outbox_events (aggregate_id, publication_order)
    WHERE published = false;

CREATE INDEX idx_ride_offers_driver_pending
    ON ride_driver_offers (driver_id, expires_at, ride_id)
    WHERE status = 'OFFERED';

ALTER TABLE drivers ADD COLUMN status_revision BIGINT NOT NULL DEFAULT 0;

ALTER TABLE administrative_regions
    ADD COLUMN boundary geometry(MultiPolygon, 4326);
ALTER TABLE administrative_regions
    ADD CONSTRAINT administrative_regions_boundary_valid
    CHECK (boundary IS NULL OR (ST_IsValid(boundary) AND NOT ST_IsEmpty(boundary)));
CREATE INDEX idx_administrative_regions_boundary
    ON administrative_regions USING GIST (boundary);

CREATE TABLE service_areas (
    id UUID PRIMARY KEY,
    name TEXT NOT NULL,
    boundary geometry(MultiPolygon, 4326) NOT NULL,
    status TEXT NOT NULL DEFAULT 'DRAFT' CHECK (status IN ('DRAFT', 'ACTIVE', 'INACTIVE')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (ST_IsValid(boundary) AND NOT ST_IsEmpty(boundary))
);
CREATE INDEX idx_service_areas_boundary
    ON service_areas USING GIST (boundary);

CREATE TABLE service_area_routes (
    id UUID PRIMARY KEY,
    origin_area_id UUID NOT NULL REFERENCES service_areas(id),
    destination_area_id UUID REFERENCES service_areas(id),
    destination_region_id UUID REFERENCES administrative_regions(id),
    active BOOLEAN NOT NULL DEFAULT false,
    CHECK (num_nonnulls(destination_area_id, destination_region_id) = 1)
);
CREATE UNIQUE INDEX idx_service_area_routes_area
    ON service_area_routes (origin_area_id, destination_area_id)
    WHERE destination_area_id IS NOT NULL;
CREATE UNIQUE INDEX idx_service_area_routes_region
    ON service_area_routes (origin_area_id, destination_region_id)
    WHERE destination_region_id IS NOT NULL;

CREATE TABLE driver_region_authorizations (
    driver_id UUID NOT NULL REFERENCES drivers(id),
    administrative_region_id UUID NOT NULL REFERENCES administrative_regions(id),
    active BOOLEAN NOT NULL DEFAULT false,
    PRIMARY KEY (driver_id, administrative_region_id)
);

ALTER TABLE rides
    ADD COLUMN destination_latitude DOUBLE PRECISION,
    ADD COLUMN destination_longitude DOUBLE PRECISION,
    ADD COLUMN pickup_administrative_region_id UUID REFERENCES administrative_regions(id),
    ADD COLUMN destination_administrative_region_id UUID REFERENCES administrative_regions(id),
    ADD COLUMN pickup_service_area_id UUID REFERENCES service_areas(id),
    ADD COLUMN destination_service_area_id UUID REFERENCES service_areas(id);
ALTER TABLE rides ADD CONSTRAINT rides_destination_coordinates_valid
    CHECK (destination_latitude IS NULL OR destination_latitude BETWEEN -90 AND 90);
ALTER TABLE rides ADD CONSTRAINT rides_destination_longitude_valid
    CHECK (destination_longitude IS NULL OR destination_longitude BETWEEN -180 AND 180);
