package postgres_test

import (
	"context"
	"errors"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"sync"
	"testing"
	"time"
)

func TestConcurrentIdentityBootstrapAndSuspension(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	repo := postgres.NewIdentityRepository(db)
	id := ports.VerifiedIdentity{Issuer: "https://securetoken.google.com/demo-test", Subject: "opaque-" + uuid.NewString(), ExpiresAt: time.Now().Add(time.Hour)}
	results := make(chan ports.Principal, 24)
	errs := make(chan error, 24)
	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); p, err := repo.Bootstrap(context.Background(), id); results <- p; errs <- err }()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var first ports.Principal
	for p := range results {
		if first.AccountID == uuid.Nil {
			first = p
		}
		if p.AccountID != first.AccountID || p.RiderID != first.RiderID || p.DriverID != uuid.Nil {
			t.Fatal("bootstrap duplicated identity or granted driver")
		}
	}
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM security_audit_records WHERE account_id=$1`, first.AccountID)
		_, _ = db.Exec(`DELETE FROM external_identities WHERE account_id=$1`, first.AccountID)
		_, _ = db.Exec(`DELETE FROM riders WHERE account_id=$1`, first.AccountID)
		_, _ = db.Exec(`DELETE FROM accounts WHERE id=$1`, first.AccountID)
	})
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM external_identities WHERE issuer=$1 AND subject=$2`, id.Issuer, id.Subject).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := db.Exec(`INSERT INTO external_identities(issuer,subject,account_id) VALUES($1,$2,$3)`, id.Issuer, id.Subject, first.AccountID); err == nil {
		t.Fatal("duplicate mapping accepted")
	}
	other := uuid.New()
	if _, err := db.Exec(`INSERT INTO accounts(id) VALUES($1)`, other); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`DELETE FROM accounts WHERE id=$1`, other)
	if _, err := db.Exec(`UPDATE external_identities SET account_id=$3 WHERE issuer=$1 AND subject=$2`, id.Issuer, id.Subject, other); err == nil {
		t.Fatal("unauthorized identity relinking accepted")
	}
	var linked int
	if err := db.QueryRow(`SELECT count(*) FROM security_audit_records WHERE account_id=$1 AND event_type='identity_linked'`, first.AccountID).Scan(&linked); err != nil || linked != 1 {
		t.Fatal("identity linking audit missing", linked, err)
	}
	if _, err := db.Exec(`UPDATE accounts SET status='SUSPENDED' WHERE id=$1`, first.AccountID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Resolve(context.Background(), id); !errors.Is(err, ports.ErrForbidden) {
		t.Fatal(err)
	}
	if _, err := repo.Bootstrap(context.Background(), id); !errors.Is(err, ports.ErrForbidden) {
		t.Fatal("bootstrap bypassed suspension", err)
	}
	var revision int64
	if err := db.QueryRow(`SELECT authorization_revision FROM accounts WHERE id=$1`, first.AccountID).Scan(&revision); err != nil || revision <= first.Revision {
		t.Fatal(revision, err)
	}
	if _, err := db.Exec(`UPDATE accounts SET authorization_revision=1 WHERE id=$1`, first.AccountID); err != nil {
		t.Fatal(err)
	}
	var after int64
	_ = db.QueryRow(`SELECT authorization_revision FROM accounts WHERE id=$1`, first.AccountID).Scan(&after)
	if after != revision {
		t.Fatal("stale revision overwrote current authorization")
	}
}
