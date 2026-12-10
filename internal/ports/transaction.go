package ports

import (
	"context"
	"database/sql"
	"errors"
)

// ErrTransactionOutcomeUnknown means commit acknowledgement failed. The caller
// must retry idempotently and must not assume that database writes rolled back.
// Advisory reservations should recover through their TTL or durable offer state.
var ErrTransactionOutcomeUnknown = errors.New("transaction outcome unknown")

// TransactionManager coordinates one local database transaction. Repository
// contracts currently use *sql.Tx; the application depends on this contract
// rather than on the concrete PostgreSQL transaction manager.
type TransactionManager interface {
	WithinTx(context.Context, func(*sql.Tx) error) error
}
