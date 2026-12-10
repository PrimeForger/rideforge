DO $$ BEGIN
IF EXISTS (SELECT 1 FROM rides WHERE status IN ('REQUESTED','MATCHING')) THEN
RAISE EXCEPTION 'drain or recreate prelaunch active rides before matching policy migration';
END IF; END $$;
ALTER TABLE rides
    ADD COLUMN matching_max_attempts INTEGER NOT NULL DEFAULT 5 CHECK (matching_max_attempts BETWEEN 1 AND 5),
    ADD COLUMN matching_retry_interval_ms BIGINT NOT NULL DEFAULT 10000 CHECK (matching_retry_interval_ms BETWEEN 1 AND 60000),
    ADD COLUMN matching_deadline_at TIMESTAMPTZ NOT NULL DEFAULT (clock_timestamp() + interval '120 seconds');
CREATE INDEX idx_rides_matching_deadline ON rides (matching_deadline_at, id)
WHERE status IN ('REQUESTED', 'MATCHING');
