// Package identityfixture provisions explicit isolated business-authorization fixtures.
// It never verifies credentials and is not imported by the production binary.
package identityfixture

import (
	"database/sql"
	"github.com/google/uuid"
	"testing"
)

func ApproveDriver(t testing.TB, db *sql.DB, driver uuid.UUID) {
	t.Helper()
	account := uuid.New()
	if _, err := db.Exec(`INSERT INTO accounts(id) VALUES($1)`, account); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE drivers SET account_id=$2,approval_status='APPROVED' WHERE id=$1`, driver, account); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM security_audit_records WHERE account_id=$1`, account)
		_, _ = db.Exec(`DELETE FROM accounts WHERE id=$1 AND NOT EXISTS(SELECT 1 FROM drivers WHERE account_id=$1)`, account)
	})
}
