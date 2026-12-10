package application

import (
	"context"
	"database/sql"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
)

type physicalCommitLoss struct {
	inner   ports.TransactionManager
	release func(context.Context)
}

func (m physicalCommitLoss) WithinTx(ctx context.Context, fn func(*sql.Tx) error) error {
	cleanup := ctx.Value(reservationCleanupKey{}).(*[]func(context.Context))
	*cleanup = append(*cleanup, m.release)
	return m.inner.WithinTx(ctx, fn)
}

// PostgreSQL sends CommandComplete("COMMIT") only after committing. Forward
// authentication/query frames, but close the real TCP connection before that
// commit reply reaches lib/pq. No SQL/credentials or protocol payloads are logged.
func commitReplyLossManager(t *testing.T, ctx context.Context) (ports.TransactionManager, <-chan struct{}) {
	t.Helper()
	u, err := url.Parse(os.Getenv("RIDEFORGE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal("invalid test DSN")
	}
	target := u.Host
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var armed atomic.Bool
	armed.Store(true)
	dropped := make(chan struct{})
	slots := make(chan struct{}, 4)
	var mu sync.Mutex
	connections := make(map[net.Conn]bool)
	var wg sync.WaitGroup
	t.Cleanup(func() {
		_ = l.Close()
		mu.Lock()
		for c := range connections {
			_ = c.Close()
		}
		mu.Unlock()
		wg.Wait()
	})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			client, err := l.Accept()
			if err != nil {
				return
			}
			select {
			case slots <- struct{}{}:
			default:
				_ = client.Close()
				continue
			}
			mu.Lock()
			connections[client] = true
			mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer func() { <-slots }()
				defer func() { mu.Lock(); delete(connections, client); mu.Unlock() }()
				defer client.Close()
				server, err := net.DialTimeout("tcp", target, 2*time.Second)
				if err != nil {
					return
				}
				defer server.Close()
				mu.Lock()
				connections[server] = true
				mu.Unlock()
				defer func() { mu.Lock(); delete(connections, client); delete(connections, server); mu.Unlock() }()
				_ = server.SetDeadline(time.Now().Add(15 * time.Second))
				_ = client.SetDeadline(time.Now().Add(15 * time.Second))
				forwardDone := make(chan struct{})
				go func() { defer close(forwardDone); _, _ = io.Copy(server, client); _ = server.Close() }()
				defer func() { _ = client.Close(); _ = server.Close(); <-forwardDone }()
				for {
					var header [5]byte
					if _, err := io.ReadFull(server, header[:]); err != nil {
						return
					}
					length := binary.BigEndian.Uint32(header[1:])
					if length < 4 || length > 16<<20 {
						return
					}
					payload := make([]byte, int(length)-4)
					if _, err := io.ReadFull(server, payload); err != nil {
						return
					}
					if header[0] == 'C' && string(payload) == "COMMIT\x00" && armed.CompareAndSwap(true, false) {
						close(dropped)
						return
					}
					if _, err := client.Write(header[:]); err != nil {
						return
					}
					if _, err := client.Write(payload); err != nil {
						return
					}
				}
			}()
		}
	}()
	u.Host = l.Addr().String()
	q := u.Query()
	q.Set("sslmode", "disable")
	u.RawQuery = q.Encode()
	db, err := postgres.NewDB(ctx, u.String())
	if err != nil {
		t.Fatal(fmt.Errorf("connect commit-loss proxy: %w", err))
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return postgres.NewTxManager(db), dropped
}

func TestPhysicalCommitReplyLossRetainsOwnerAndReplaysMarker(t *testing.T) {
	testAcknowledgementLoss(t, true)
}
