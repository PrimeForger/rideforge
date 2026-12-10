package outbox_test

import (
	"context"
	"database/sql"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/kafka"
	relay "github.com/ashadashraf/ride-hail-app/internal/infrastructure/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/google/uuid"
	segmentkafka "github.com/segmentio/kafka-go"
)

type checkpointPublisher struct {
	producer     *kafka.Producer
	mode, marker string
}

func (p checkpointPublisher) PublishRaw(ctx context.Context, key string, payload []byte) error {
	if p.mode == "after_ack" {
		if err := p.producer.PublishRaw(ctx, key, payload); err != nil {
			return err
		}
	}
	if err := os.WriteFile(p.marker, []byte("checkpoint"), 0600); err != nil {
		return err
	}
	select {} // Deliberately killed by the parent; never used in application code.
}

func TestRelayProcessHelper(t *testing.T) {
	if os.Getenv("RELAY_PROCESS_HELPER") != "1" {
		t.Skip("subprocess entry point")
	}
	ctx := context.Background()
	db, err := sql.Open("postgres", os.Getenv("RELAY_PROCESS_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	producer := kafka.NewProducer([]string{os.Getenv("RELAY_PROCESS_BROKER")}, os.Getenv("RELAY_PROCESS_TOPIC"))
	defer producer.Close()
	if err := relay.NewWorker(postgres.NewOutboxRepository(db), checkpointPublisher{producer, os.Getenv("RELAY_PROCESS_MODE"), os.Getenv("RELAY_PROCESS_MARKER")}, 100*time.Millisecond).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestBrokerActualPublisherProcessDeath(t *testing.T) {
	broker := relayBroker(t)
	for _, mode := range []string{"before_publish", "after_ack"} {
		t.Run(mode, func(t *testing.T) {
			db := relayTestDB(t)
			var schema string
			if err := db.QueryRow("SELECT current_schema()").Scan(&schema); err != nil {
				t.Fatal(err)
			}
			dsn, err := url.Parse(os.Getenv("RIDEFORGE_TEST_DATABASE_URL"))
			if err != nil {
				t.Fatal(err)
			}
			q := dsn.Query()
			q.Set("search_path", schema)
			dsn.RawQuery = q.Encode()
			topic := relayTopic(t, broker, 1)
			aggregate := uuid.New()
			payload, eventID := relayEnvelope(t, aggregate, "ride.requested")
			id := relayInsertType(t, db, aggregate, "ride.requested", payload)
			marker := filepath.Join(t.TempDir(), "checkpoint")
			child := exec.Command(os.Args[0], "-test.run=^TestRelayProcessHelper$", "-test.timeout=2m")
			child.Env = append(os.Environ(), "RELAY_PROCESS_HELPER=1", "RELAY_PROCESS_DSN="+dsn.String(), "RELAY_PROCESS_BROKER="+broker, "RELAY_PROCESS_TOPIC="+topic, "RELAY_PROCESS_MODE="+mode, "RELAY_PROCESS_MARKER="+marker)
			if err := child.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
			ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
			defer cancel()
			for {
				if _, err := os.Stat(marker); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("child did not reach checkpoint")
				case <-time.After(20 * time.Millisecond):
				}
			}
			var published bool
			var token uuid.UUID
			if err := db.QueryRow(`SELECT published,claim_token FROM outbox_events WHERE id=$1`, id).Scan(&published, &token); err != nil {
				t.Fatal(err)
			}
			if published || token == uuid.Nil {
				t.Fatal("claim/finalization boundary violated")
			}
			if err := child.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = child.Wait()
			// Wait for the real PostgreSQL 30-second lease, rather than editing its clock.
			for {
				var due bool
				if err := db.QueryRow(`SELECT claimed_until<=clock_timestamp() FROM outbox_events WHERE id=$1`, id).Scan(&due); err != nil {
					t.Fatal(err)
				}
				if due {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("lease did not expire")
				case <-time.After(100 * time.Millisecond):
				}
			}
			producer := kafka.NewProducer([]string{broker}, topic)
			defer producer.Close()
			if err := relay.NewWorker(postgres.NewOutboxRepository(db), producer, 100*time.Millisecond).RunOnce(ctx); err != nil {
				t.Fatal(err)
			}
			if err := db.QueryRow(`SELECT published FROM outbox_events WHERE id=$1`, id).Scan(&published); err != nil || !published {
				t.Fatalf("recovery finalized=%v error=%v", published, err)
			}
			reader := segmentkafka.NewReader(segmentkafka.ReaderConfig{Brokers: []string{broker}, Topic: topic, GroupID: "crash-check-" + uuid.NewString(), StartOffset: segmentkafka.FirstOffset, MaxWait: 100 * time.Millisecond})
			defer reader.Close()
			count := 1
			if mode == "after_ack" {
				count = 2
			}
			for i := 0; i < count; i++ {
				msg, event := fetchRelayEnvelope(t, ctx, reader)
				if event.ID != eventID || string(msg.Key) != aggregate.String() {
					t.Fatal("event ID or aggregate key changed on recovery")
				}
			}
		})
	}
}
