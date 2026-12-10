package outbox_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	urlpkg "net/url"
	"os"
	"strings"
	"testing"
	"time"

	domainoutbox "github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	relay "github.com/ashadashraf/ride-hail-app/internal/infrastructure/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

func relayTestDB(t *testing.T) *sql.DB {
	t.Helper()
	url := os.Getenv("RIDEFORGE_TEST_DATABASE_URL")
	if url == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_POSTGRES_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_DATABASE_URL is required")
		}
		t.Skip("RIDEFORGE_TEST_DATABASE_URL is unset")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	admin, err := postgres.NewDB(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	schema := "stage82c_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if _, err := admin.ExecContext(ctx, fmt.Sprintf("CREATE SCHEMA %s", schema)); err != nil {
		_ = admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.ExecContext(context.Background(), fmt.Sprintf("DROP SCHEMA %s CASCADE", schema))
		_ = admin.Close()
	})
	if _, err := admin.ExecContext(ctx, fmt.Sprintf("CREATE TABLE %s.outbox_events (LIKE public.outbox_events INCLUDING ALL)", schema)); err != nil {
		t.Fatal(err)
	}
	parsedURL, err := urlpkg.Parse(url)
	if err != nil {
		t.Fatal(err)
	}
	query := parsedURL.Query()
	query.Set("search_path", schema)
	parsedURL.RawQuery = query.Encode()
	db, err := postgres.NewDB(ctx, parsedURL.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func relayInsert(t *testing.T, db *sql.DB, aggregate uuid.UUID, payload []byte) uuid.UUID {
	return relayInsertType(t, db, aggregate, "ride.requested", payload)
}

func relayInsertType(t *testing.T, db *sql.DB, aggregate uuid.UUID, eventType string, payload []byte) uuid.UUID {
	t.Helper()
	tx, err := db.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	event := domainoutbox.NewEvent(aggregate, eventType, payload)
	if err := postgres.NewOutboxRepository(db).Insert(context.Background(), tx, event); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return event.ID
}

type recordedPublication struct {
	key     string
	payload string
}

type recordingPublisher struct {
	failureKey string
	hook       func() error
	messages   []recordedPublication
}

func (p *recordingPublisher) PublishRaw(_ context.Context, key string, payload []byte) error {
	if p.hook != nil {
		if err := p.hook(); err != nil {
			return err
		}
	}
	if key == p.failureKey {
		return errors.New("injected Kafka failure")
	}
	p.messages = append(p.messages, recordedPublication{key: key, payload: string(payload)})
	return nil
}

type failFinalizeOnce struct {
	ports.OutboxRepository
	failed bool
}

func (r *failFinalizeOnce) MarkPublished(ctx context.Context, id, token uuid.UUID) (bool, error) {
	if !r.failed {
		r.failed = true
		return false, errors.New("injected database finalization failure")
	}
	return r.OutboxRepository.MarkPublished(ctx, id, token)
}

func TestOutboxWorkerReplaysAfterAcknowledgementAndFinalizationFailure(t *testing.T) {
	db := relayTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	aggregate := uuid.New()
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id = $1`, aggregate) })
	payload := []byte(`{"id":"` + uuid.NewString() + `","type":"ride.requested","aggregate":"` + aggregate.String() + `"}`)
	eventID := relayInsert(t, db, aggregate, payload)
	repo := &failFinalizeOnce{OutboxRepository: postgres.NewOutboxRepository(db)}
	producer := &recordingPublisher{}
	if err := relay.NewWorker(repo, producer, 100*time.Millisecond).RunOnce(ctx); err == nil {
		t.Fatal("expected finalization failure")
	}
	var published bool
	if err := db.QueryRowContext(ctx, `SELECT published FROM outbox_events WHERE id = $1`, eventID).Scan(&published); err != nil || published {
		t.Fatalf("after failed finalization: published=%v, err=%v", published, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE outbox_events SET claimed_until = clock_timestamp() - interval '1 second' WHERE id = $1`, eventID); err != nil {
		t.Fatal(err)
	}
	if err := relay.NewWorker(repo, producer, 100*time.Millisecond).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if len(producer.messages) != 2 || producer.messages[0] != producer.messages[1] || producer.messages[0].key != aggregate.String() {
		t.Fatalf("replay publications = %+v", producer.messages)
	}
	var original, replayed map[string]any
	if err := json.Unmarshal(payload, &original); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(producer.messages[0].payload), &replayed); err != nil {
		t.Fatal(err)
	}
	if original["id"] != replayed["id"] || original["type"] != replayed["type"] || original["aggregate"] != replayed["aggregate"] {
		t.Fatalf("replay envelope = %v, want %v", replayed, original)
	}
	if err := db.QueryRowContext(ctx, `SELECT published FROM outbox_events WHERE id = $1`, eventID).Scan(&published); err != nil || !published {
		t.Fatalf("after replay: published=%v, err=%v", published, err)
	}
}

func TestOutboxWorkerPublishesWithoutHoldingRowLockAcrossNetwork(t *testing.T) {
	db := relayTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	aggregate := uuid.New()
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id = $1`, aggregate) })
	eventID := relayInsert(t, db, aggregate, []byte(`{"type":"ride.requested"}`))
	producer := &recordingPublisher{hook: func() error {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err := tx.ExecContext(ctx, `SET LOCAL lock_timeout = '100ms'`); err != nil {
			return err
		}
		var id uuid.UUID
		return tx.QueryRowContext(ctx, `SELECT id FROM outbox_events WHERE id = $1 FOR UPDATE`, eventID).Scan(&id)
	}}
	if err := relay.NewWorker(postgres.NewOutboxRepository(db), producer, 100*time.Millisecond).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestOutboxWorkerFailureDoesNotBlockAnotherAggregate(t *testing.T) {
	db := relayTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	badRide, goodRide := uuid.New(), uuid.New()
	t.Cleanup(func() {
		_, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id IN ($1, $2)`, badRide, goodRide)
	})
	badID := relayInsert(t, db, badRide, []byte(`{"type":"ride.requested"}`))
	goodID := relayInsert(t, db, goodRide, []byte(`{"type":"ride.requested"}`))
	producer := &recordingPublisher{failureKey: badRide.String()}
	if err := relay.NewWorker(postgres.NewOutboxRepository(db), producer, 100*time.Millisecond).RunOnce(ctx); err == nil {
		t.Fatal("expected Kafka failure")
	}
	var badPublished, goodPublished bool
	if err := db.QueryRowContext(ctx, `SELECT published FROM outbox_events WHERE id = $1`, badID).Scan(&badPublished); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT published FROM outbox_events WHERE id = $1`, goodID).Scan(&goodPublished); err != nil {
		t.Fatal(err)
	}
	if badPublished || !goodPublished || len(producer.messages) != 1 || producer.messages[0].key != goodRide.String() {
		t.Fatalf("bad=%v good=%v publications=%+v", badPublished, goodPublished, producer.messages)
	}
}
