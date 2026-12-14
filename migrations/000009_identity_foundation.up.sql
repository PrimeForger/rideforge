CREATE TABLE accounts (
 id UUID PRIMARY KEY,
 status TEXT NOT NULL DEFAULT 'ACTIVE' CHECK(status IN ('ACTIVE','SUSPENDED','CLOSED')),
 authorization_revision BIGINT NOT NULL DEFAULT 1 CHECK(authorization_revision > 0),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE TABLE external_identities (
 issuer TEXT NOT NULL CHECK(length(issuer) BETWEEN 1 AND 256),
 subject TEXT NOT NULL CHECK(length(subject) BETWEEN 1 AND 128),
 account_id UUID NOT NULL REFERENCES accounts(id),
 created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
 PRIMARY KEY(issuer,subject),
 UNIQUE(account_id,issuer)
);
CREATE TABLE riders (
 id UUID PRIMARY KEY,
 account_id UUID NOT NULL UNIQUE REFERENCES accounts(id)
);
ALTER TABLE drivers ADD COLUMN account_id UUID UNIQUE REFERENCES accounts(id),
 ADD COLUMN approval_status TEXT NOT NULL DEFAULT 'PENDING' CHECK(approval_status IN ('PENDING','APPROVED','REJECTED','SUSPENDED'));
CREATE TABLE security_audit_records (
 id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 account_id UUID REFERENCES accounts(id),
 event_type TEXT NOT NULL,
 occurred_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX security_audit_account_time ON security_audit_records(account_id,occurred_at);

CREATE FUNCTION rideforge_audit_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF TG_OP='UPDATE' THEN
  IF NEW.account_id IS DISTINCT FROM OLD.account_id OR NEW.issuer IS DISTINCT FROM OLD.issuer OR NEW.subject IS DISTINCT FROM OLD.subject THEN
   RAISE EXCEPTION 'identity relinking requires reviewed recovery migration' USING ERRCODE='42501';
  END IF;
 ELSE
  INSERT INTO security_audit_records(account_id,event_type) VALUES(NEW.account_id,'identity_linked');
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER audit_external_identity AFTER INSERT ON external_identities
 FOR EACH ROW EXECUTE FUNCTION rideforge_audit_identity();
CREATE TRIGGER fence_external_identity BEFORE UPDATE ON external_identities
 FOR EACH ROW EXECUTE FUNCTION rideforge_audit_identity();

CREATE FUNCTION rideforge_audit_region_grant() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE affected_driver UUID; owner_account UUID;
BEGIN
 IF TG_OP='DELETE' THEN affected_driver:=OLD.driver_id; ELSE affected_driver:=NEW.driver_id; END IF;
 SELECT account_id INTO owner_account FROM drivers WHERE id=affected_driver;
 -- Region grants are read directly in matching/assignment, never cached in a
 -- principal. Do not take an account UPDATE lock after the grant lock.
 INSERT INTO security_audit_records(account_id,event_type) VALUES(owner_account,'driver_region_grant_changed');
 IF TG_OP='DELETE' THEN RETURN OLD; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER audit_driver_region_grant AFTER INSERT OR UPDATE OR DELETE ON driver_region_authorizations
 FOR EACH ROW EXECUTE FUNCTION rideforge_audit_region_grant();

-- Final database guards serialize new operational decisions with account suspension.
-- Workers use these guards without contacting Firebase. Unmapped legacy supply is denied.
CREATE FUNCTION rideforge_driver_operational(driver UUID) RETURNS BOOLEAN
LANGUAGE sql STABLE AS $$
 SELECT EXISTS(SELECT 1 FROM drivers d JOIN accounts a ON a.id=d.account_id
 WHERE d.id=driver AND d.approval_status='APPROVED' AND a.status='ACTIVE')
$$;
CREATE FUNCTION rideforge_guard_new_offer() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE allowed BOOLEAN;
BEGIN
 SELECT d.approval_status='APPROVED' AND a.status='ACTIVE' INTO allowed
 FROM drivers d JOIN accounts a ON a.id=d.account_id WHERE d.id=NEW.driver_id FOR SHARE OF d,a;
 IF allowed IS DISTINCT FROM TRUE THEN RAISE EXCEPTION 'driver operational authorization denied' USING ERRCODE='42501'; END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER guard_new_offer BEFORE INSERT OR UPDATE OF status ON ride_driver_offers
 FOR EACH ROW WHEN (NEW.status IN ('OFFERED','ACCEPTED')) EXECUTE FUNCTION rideforge_guard_new_offer();

CREATE FUNCTION rideforge_audit_account() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.status IS DISTINCT FROM OLD.status THEN
  NEW.authorization_revision := OLD.authorization_revision+1;
  INSERT INTO security_audit_records(account_id,event_type) VALUES(NEW.id,'account_status_changed');
 ELSE
  NEW.authorization_revision := GREATEST(NEW.authorization_revision,OLD.authorization_revision);
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER audit_account_status BEFORE UPDATE ON accounts FOR EACH ROW EXECUTE FUNCTION rideforge_audit_account();
CREATE FUNCTION rideforge_audit_driver() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF NEW.account_id IS DISTINCT FROM OLD.account_id AND OLD.account_id IS NOT NULL THEN
  RAISE EXCEPTION 'driver identity relinking requires explicit recovery migration' USING ERRCODE='42501';
 END IF;
 IF NEW.approval_status IS DISTINCT FROM OLD.approval_status OR NEW.account_id IS DISTINCT FROM OLD.account_id THEN
  UPDATE accounts SET authorization_revision=authorization_revision+1 WHERE id=NEW.account_id;
  INSERT INTO security_audit_records(account_id,event_type) VALUES(NEW.account_id,'driver_authorization_changed');
 END IF;
 RETURN NEW;
END $$;
CREATE TRIGGER audit_driver_authorization BEFORE UPDATE OF approval_status,account_id ON drivers
 FOR EACH ROW EXECUTE FUNCTION rideforge_audit_driver();
