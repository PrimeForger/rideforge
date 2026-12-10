package outbox_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/kafka"
	relay "github.com/ashadashraf/ride-hail-app/internal/infrastructure/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/google/uuid"
	segmentkafka "github.com/segmentio/kafka-go"
)

func relayBroker(t *testing.T) string {
	t.Helper()
	broker := os.Getenv("RIDEFORGE_TEST_KAFKA_BROKERS")
	if broker == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_KAFKA_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_KAFKA_BROKERS is required")
		}
		t.Skip("RIDEFORGE_TEST_KAFKA_BROKERS is unset")
	}
	return broker
}

func relayTopic(t *testing.T, broker string, partitions int) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	conn, err := segmentkafka.DialContext(ctx, "tcp", broker)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	topic := "rideforge-stage82c-" + uuid.NewString()
	if err := conn.CreateTopics(segmentkafka.TopicConfig{Topic: topic, NumPartitions: partitions, ReplicationFactor: 1}); err != nil {
		t.Fatal(err)
	}
	for partition := 0; partition < partitions; partition++ {
		for {
			leader, err := segmentkafka.DialLeader(ctx, "tcp", broker, topic, partition)
			if err == nil {
				_ = leader.Close()
				break
			}
			if ctx.Err() != nil {
				t.Fatalf("wait for topic partition %d: %v", partition, err)
			}
			time.Sleep(100 * time.Millisecond)
		}
	}
	probe := kafka.NewProducer([]string{broker}, topic)
	defer probe.Close()
	for {
		if err := probe.PublishRaw(ctx, "stage82c-probe", []byte(`{"probe":true}`)); err == nil {
			break
		} else if ctx.Err() != nil {
			t.Fatalf("wait for Kafka publication readiness: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return topic
}

func fetchRelayEnvelope(t *testing.T, ctx context.Context, reader *segmentkafka.Reader) (segmentkafka.Message, appevents.Envelope) {
	t.Helper()
	for {
		message, err := reader.FetchMessage(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var envelope appevents.Envelope
		if err := json.Unmarshal(message.Value, &envelope); err != nil {
			t.Fatal(err)
		}
		if envelope.ID != "" {
			return message, envelope
		}
	}
}

func relayEnvelope(t *testing.T, aggregate uuid.UUID, eventType string) ([]byte, string) {
	t.Helper()
	id := uuid.NewString()
	payload, err := json.Marshal(appevents.Envelope{ID: id, Type: eventType, Aggregate: aggregate.String(), Data: map[string]string{"ride_id": aggregate.String()}, Occurred: time.Now()})
	if err != nil {
		t.Fatal(err)
	}
	return payload, id
}

type blockedKafkaPublisher struct {
	producer *kafka.Producer
	entered  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (p *blockedKafkaPublisher) PublishRaw(ctx context.Context, key string, payload []byte) error {
	p.once.Do(func() { close(p.entered) })
	select {
	case <-p.release:
	case <-ctx.Done():
		return ctx.Err()
	}
	return p.producer.PublishRaw(ctx, key, payload)
}

func TestBrokerConcurrentPublishersKeepRideOrderAndPartition(t *testing.T) {
	broker := relayBroker(t)
	db := relayTestDB(t)
	topic := relayTopic(t, broker, 3)
	rideA, rideB := uuid.New(), uuid.New()
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id IN ($1, $2)`, rideA, rideB) })
	firstPayload, firstID := relayEnvelope(t, rideA, "ride.requested")
	secondPayload, secondID := relayEnvelope(t, rideA, "matching.started")
	otherPayload, otherID := relayEnvelope(t, rideB, "ride.requested")
	relayInsertType(t, db, rideA, "ride.requested", firstPayload)
	relayInsertType(t, db, rideA, "matching.started", secondPayload)
	relayInsertType(t, db, rideB, "ride.requested", otherPayload)
	producerA, producerB := kafka.NewProducer([]string{broker}, topic), kafka.NewProducer([]string{broker}, topic)
	defer producerA.Close()
	defer producerB.Close()
	blocked := &blockedKafkaPublisher{producer: producerA, entered: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	firstDone := make(chan error, 1)
	go func() {
		firstDone <- relay.NewWorker(postgres.NewOutboxRepository(db), blocked, 100*time.Millisecond).RunOnce(ctx)
	}()
	select {
	case <-blocked.entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	secondDone := make(chan error, 1)
	go func() {
		secondDone <- relay.NewWorker(postgres.NewOutboxRepository(db), producerB, 100*time.Millisecond).RunOnce(ctx)
	}()
	if err := <-secondDone; err != nil {
		t.Fatal(err)
	}
	close(blocked.release)
	if err := <-firstDone; err != nil {
		t.Fatal(err)
	}

	reader := segmentkafka.NewReader(segmentkafka.ReaderConfig{Brokers: []string{broker}, Topic: topic, GroupID: "stage82c-" + uuid.NewString(), StartOffset: segmentkafka.FirstOffset, MaxWait: 100 * time.Millisecond})
	defer reader.Close()
	seen := make(map[string]segmentkafka.Message)
	for i := 0; i < 3; i++ {
		message, envelope := fetchRelayEnvelope(t, ctx, reader)
		if string(message.Key) != envelope.Aggregate {
			t.Fatalf("Kafka key=%q, envelope aggregate=%q", message.Key, envelope.Aggregate)
		}
		seen[envelope.ID] = message
	}
	if len(seen) != 3 || seen[firstID].Partition != seen[secondID].Partition || seen[firstID].Offset >= seen[secondID].Offset || string(seen[otherID].Key) != rideB.String() {
		t.Fatalf("broker order/partitions: first=%v second=%v other=%v", seen[firstID], seen[secondID], seen[otherID])
	}
}

func TestBrokerReplayAfterDatabaseFinalizationFailure(t *testing.T) {
	broker := relayBroker(t)
	db := relayTestDB(t)
	topic := relayTopic(t, broker, 2)
	rideID := uuid.New()
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id = $1`, rideID) })
	payload, envelopeID := relayEnvelope(t, rideID, "ride.requested")
	eventID := relayInsert(t, db, rideID, payload)
	producer := kafka.NewProducer([]string{broker}, topic)
	defer producer.Close()
	repo := &failFinalizeOnce{OutboxRepository: postgres.NewOutboxRepository(db)}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := relay.NewWorker(repo, producer, 100*time.Millisecond).RunOnce(ctx); err == nil {
		t.Fatal("expected database finalization error")
	}
	if !repo.failed {
		t.Fatal("Kafka publication failed before the finalization failure was exercised")
	}
	if _, err := db.ExecContext(ctx, `UPDATE outbox_events SET claimed_until = clock_timestamp() - interval '1 second' WHERE id = $1`, eventID); err != nil {
		t.Fatal(err)
	}
	if err := relay.NewWorker(repo, producer, 100*time.Millisecond).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	reader := segmentkafka.NewReader(segmentkafka.ReaderConfig{Brokers: []string{broker}, Topic: topic, GroupID: "stage82c-" + uuid.NewString(), StartOffset: segmentkafka.FirstOffset, MaxWait: 100 * time.Millisecond})
	defer reader.Close()
	for i := 0; i < 2; i++ {
		message, envelope := fetchRelayEnvelope(t, ctx, reader)
		if envelope.ID != envelopeID || string(message.Key) != rideID.String() {
			t.Fatalf("duplicate broker event id/key=%s/%s", envelope.ID, message.Key)
		}
	}
}

func TestBrokerOutageLeavesOutboxPendingForRecovery(t *testing.T) {
	broker := relayBroker(t)
	db := relayTestDB(t)
	topic := relayTopic(t, broker, 1)
	rideID := uuid.New()
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM outbox_events WHERE aggregate_id = $1`, rideID) })
	payload, _ := relayEnvelope(t, rideID, "ride.requested")
	eventID := relayInsert(t, db, rideID, payload)
	dead := kafka.NewProducer([]string{"127.0.0.1:1"}, topic)
	defer dead.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := relay.NewWorker(postgres.NewOutboxRepository(db), dead, 100*time.Millisecond).RunOnce(ctx); err == nil || errors.Is(err, context.Canceled) {
		t.Fatalf("broker outage = %v", err)
	}
	var published bool
	if err := db.QueryRowContext(ctx, `SELECT published FROM outbox_events WHERE id = $1`, eventID).Scan(&published); err != nil || published {
		t.Fatalf("outage published=%v, err=%v", published, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE outbox_events SET next_attempt_at = clock_timestamp() - interval '1 second' WHERE id = $1`, eventID); err != nil {
		t.Fatal(err)
	}
	live := kafka.NewProducer([]string{broker}, topic)
	defer live.Close()
	if err := relay.NewWorker(postgres.NewOutboxRepository(db), live, 100*time.Millisecond).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRowContext(ctx, `SELECT published FROM outbox_events WHERE id = $1`, eventID).Scan(&published); err != nil || !published {
		t.Fatalf("recovery published=%v, err=%v", published, err)
	}
}

func TestBrokerRecoversAbandonedClaimBeforePublication(t *testing.T) {
	broker := relayBroker(t)
	db := relayTestDB(t)
	topic := relayTopic(t, broker, 1)
	rideID := uuid.New()
	payload, envelopeID := relayEnvelope(t, rideID, "ride.requested")
	eventID := relayInsert(t, db, rideID, payload)
	repo := postgres.NewOutboxRepository(db)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	abandoned, err := repo.ClaimNext(ctx)
	if err != nil || abandoned == nil || abandoned.Event.ID != eventID {
		t.Fatalf("abandoned claim = %v, %v", abandoned, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE outbox_events SET claimed_until = clock_timestamp() - interval '1 second' WHERE id = $1`, eventID); err != nil {
		t.Fatal(err)
	}
	producer := kafka.NewProducer([]string{broker}, topic)
	defer producer.Close()
	if err := relay.NewWorker(postgres.NewOutboxRepository(db), producer, 100*time.Millisecond).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if ok, err := repo.MarkPublished(ctx, eventID, abandoned.Token); err != nil || ok {
		t.Fatalf("stale owner finalized after takeover: %v, %v", ok, err)
	}
	reader := segmentkafka.NewReader(segmentkafka.ReaderConfig{Brokers: []string{broker}, Topic: topic, Partition: 0, MaxWait: 100 * time.Millisecond})
	defer reader.Close()
	if err := reader.SetOffset(segmentkafka.FirstOffset); err != nil {
		t.Fatal(err)
	}
	message, envelope := fetchRelayEnvelope(t, ctx, reader)
	if envelope.ID != envelopeID || string(message.Key) != rideID.String() {
		t.Fatalf("recovered publication id/key=%s/%s", envelope.ID, message.Key)
	}
}

func TestBrokerDelayedOldPublisherCannotFinalizeAfterTakeover(t *testing.T) {
	broker := relayBroker(t)
	db := relayTestDB(t)
	topic := relayTopic(t, broker, 1)
	rideID := uuid.New()
	payload, envelopeID := relayEnvelope(t, rideID, "ride.requested")
	eventID := relayInsert(t, db, rideID, payload)
	oldProducer := kafka.NewProducer([]string{broker}, topic)
	newProducer := kafka.NewProducer([]string{broker}, topic)
	defer oldProducer.Close()
	defer newProducer.Close()
	blocked := &blockedKafkaPublisher{producer: oldProducer, entered: make(chan struct{}), release: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	oldDone := make(chan error, 1)
	go func() {
		oldDone <- relay.NewWorker(postgres.NewOutboxRepository(db), blocked, 100*time.Millisecond).RunOnce(ctx)
	}()
	select {
	case <-blocked.entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := db.ExecContext(ctx, `UPDATE outbox_events SET claimed_until = clock_timestamp() - interval '1 second' WHERE id = $1`, eventID); err != nil {
		t.Fatal(err)
	}
	if err := relay.NewWorker(postgres.NewOutboxRepository(db), newProducer, 100*time.Millisecond).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	close(blocked.release)
	if err := <-oldDone; err == nil {
		t.Fatal("stale publisher unexpectedly finalized the recovered claim")
	}
	var published bool
	var attempts int
	if err := db.QueryRowContext(ctx, `SELECT published, attempt_count FROM outbox_events WHERE id = $1`, eventID).Scan(&published, &attempts); err != nil || !published || attempts != 2 {
		t.Fatalf("recovered row published=%v attempts=%d err=%v", published, attempts, err)
	}
	reader := segmentkafka.NewReader(segmentkafka.ReaderConfig{Brokers: []string{broker}, Topic: topic, Partition: 0, MaxWait: 100 * time.Millisecond})
	defer reader.Close()
	if err := reader.SetOffset(segmentkafka.FirstOffset); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		message, envelope := fetchRelayEnvelope(t, ctx, reader)
		if envelope.ID != envelopeID || string(message.Key) != rideID.String() {
			t.Fatalf("publication %d id/key=%s/%s", i, envelope.ID, message.Key)
		}
	}
}

func TestBrokerPublishesRideDispatchSequenceInOrder(t *testing.T) {
	broker := relayBroker(t)
	db := relayTestDB(t)
	topic := relayTopic(t, broker, 3)
	rideID := uuid.New()
	types := []string{
		"ride.requested", "matching.started", "driver.offered",
		"driver.timeout.processed", "matching.retry", "driver.offered",
		"driver.accepted", "ride.accepted",
	}
	ids := make([]string, len(types))
	for i, eventType := range types {
		payload, id := relayEnvelope(t, rideID, eventType)
		ids[i] = id
		relayInsertType(t, db, rideID, eventType, payload)
	}
	producer := kafka.NewProducer([]string{broker}, topic)
	defer producer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := relay.NewWorker(postgres.NewOutboxRepository(db), producer, 100*time.Millisecond).RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	reader := segmentkafka.NewReader(segmentkafka.ReaderConfig{Brokers: []string{broker}, Topic: topic, GroupID: "stage82c-" + uuid.NewString(), StartOffset: segmentkafka.FirstOffset, MaxWait: 100 * time.Millisecond})
	defer reader.Close()
	partition := -1
	for i, wantType := range types {
		message, envelope := fetchRelayEnvelope(t, ctx, reader)
		if envelope.ID != ids[i] || envelope.Type != wantType || envelope.Aggregate != rideID.String() || string(message.Key) != rideID.String() {
			t.Fatalf("event %d id/type/aggregate/key=%s/%s/%s/%s", i, envelope.ID, envelope.Type, envelope.Aggregate, message.Key)
		}
		if i == 0 {
			partition = message.Partition
		} else if message.Partition != partition {
			t.Fatalf("event %d partition=%d, first=%d", i, message.Partition, partition)
		}
	}
}
