package ports

import (
	"context"
	"database/sql"
)

// TransactionManager coordinates one local database transaction. Repository
// contracts currently use *sql.Tx; the application depends on this contract
// rather than on the concrete PostgreSQL transaction manager.
type TransactionManager interface {
	WithinTx(context.Context, func(*sql.Tx) error) error
}
