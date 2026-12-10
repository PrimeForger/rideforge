DO $$ BEGIN
IF EXISTS (SELECT 1 FROM rides WHERE status IN ('REQUESTED','MATCHING')) THEN
RAISE EXCEPTION 'drain or recreate prelaunch active rides before matching policy rollback';
END IF; END $$;
DROP INDEX idx_rides_matching_deadline;
ALTER TABLE rides DROP COLUMN matching_deadline_at, DROP COLUMN matching_retry_interval_ms, DROP COLUMN matching_max_attempts;
