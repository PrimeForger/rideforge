package application

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"go.uber.org/zap"
)

type cleanupTransaction struct {
	err      error
	released *bool
}

func (m cleanupTransaction) WithinTx(ctx context.Context, _ func(*sql.Tx) error) error {
	cleanup := ctx.Value(reservationCleanupKey{}).(*[]func(context.Context))
	*cleanup = append(*cleanup, func(context.Context) { *m.released = true })
	return m.err
}

func TestTransactionCleanupRequiresKnownRollback(t *testing.T) {
	for _, tc := range []struct {
		name        string
		err         error
		wantRelease bool
	}{
		{"rollback", errors.New("callback failed"), true},
		{"unknown_commit", ports.ErrTransactionOutcomeUnknown, false},
		{"committed", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			released := false
			router := &EventRouter{txManager: cleanupTransaction{tc.err, &released}, logger: zap.NewNop()}
			err := router.handleTransactional(context.Background(), appevents.Envelope{Type: "matching.started"})
			if !errors.Is(err, tc.err) || released != tc.wantRelease {
				t.Fatalf("error=%v released=%v, want %v/%v", err, released, tc.err, tc.wantRelease)
			}
		})
	}
}
