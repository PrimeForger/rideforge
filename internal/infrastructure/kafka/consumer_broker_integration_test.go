package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/google/uuid"
	segmentkafka "github.com/segmentio/kafka-go"
)

func brokerAddress(t *testing.T) string {
	t.Helper()
	address := os.Getenv("RIDEFORGE_TEST_KAFKA_BROKERS")
	if address == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_KAFKA_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_KAFKA_BROKERS is required")
		}
		t.Skip("RIDEFORGE_TEST_KAFKA_BROKERS is unset")
	}
	return strings.Split(address, ",")[0]
}

func brokerTopic(t *testing.T, broker string) string {
	t.Helper()
	topic := "rideforge-stage82a-" + uuid.NewString()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	conn, err := segmentkafka.DialContext(ctx, "tcp", broker)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.CreateTopics(segmentkafka.TopicConfig{Topic: topic, NumPartitions: 1, ReplicationFactor: 1}); err != nil {
		t.Fatal(err)
	}
	for {
		leader, err := segmentkafka.DialLeader(ctx, "tcp", broker, topic, 0)
		if err == nil {
			_ = leader.Close()
			break
		}
		if ctx.Err() != nil {
			t.Fatalf("wait for topic leader: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	return topic
}

func brokerReader(broker, topic, group string) *segmentkafka.Reader {
	return segmentkafka.NewReader(segmentkafka.ReaderConfig{
		Brokers: []string{broker}, Topic: topic, GroupID: group,
		StartOffset: segmentkafka.FirstOffset, MaxWait: 100 * time.Millisecond,
	})
}

func writeBrokerMessage(t *testing.T, broker, topic string, payload []byte) {
	t.Helper()
	producer := NewProducer([]string{broker}, topic)
	defer producer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for {
		err := producer.PublishRaw(ctx, "test", payload)
		if err == nil {
			return
		}
		if ctx.Err() != nil {
			t.Fatalf("publish source message: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func fetchBrokerMessage(t *testing.T, reader *segmentkafka.Reader) segmentkafka.Message {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	message, err := reader.FetchMessage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return message
}

func assertNoRedelivery(t *testing.T, broker, topic, group string) {
	t.Helper()
	reader := brokerReader(broker, topic, group)
	defer reader.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if msg, err := reader.FetchMessage(ctx); err == nil {
		t.Fatalf("committed message redelivered at offset %d", msg.Offset)
	} else if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("fetch after commit: %v", err)
	}
}

func TestBrokerAcknowledgedDLQAndSourceCommit(t *testing.T) {
	broker := brokerAddress(t)
	sourceTopic, dlqTopic := brokerTopic(t, broker), brokerTopic(t, broker)
	group := "stage82a-" + uuid.NewString()
	original := []byte(`{"id":`)
	writeBrokerMessage(t, broker, sourceTopic, original)
	reader := brokerReader(broker, sourceTopic, group)
	producer := NewProducer([]string{broker}, dlqTopic)
	consumer := &Consumer{reader: reader, dlqProducer: producer}
	msg := fetchBrokerMessage(t, reader)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := consumer.processMessage(ctx, msg, func(_ context.Context, payload []byte) error {
		var envelope appevents.Envelope
		return appevents.Permanent(json.Unmarshal(payload, &envelope))
	}, RetryPolicy{MaxAttempts: 3}.normalized()); err != nil {
		t.Fatal(err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := producer.Close(); err != nil {
		t.Fatal(err)
	}

	dlqReader := segmentkafka.NewReader(segmentkafka.ReaderConfig{
		Brokers: []string{broker}, Topic: dlqTopic, Partition: 0, MaxWait: 100 * time.Millisecond,
	})
	defer dlqReader.Close()
	if err := dlqReader.SetOffset(segmentkafka.FirstOffset); err != nil {
		t.Fatal(err)
	}
	recordMessage := fetchBrokerMessage(t, dlqReader)
	var record DLQRecord
	if err := json.Unmarshal(recordMessage.Value, &record); err != nil {
		t.Fatal(err)
	}
	if record.OriginalTopic != sourceTopic || record.Offset != msg.Offset || string(record.OriginalPayload) != string(original) || record.FailureCategory != "permanent" || record.Attempts != 1 {
		t.Fatalf("DLQ mismatch: %+v", record)
	}
	assertNoRedelivery(t, broker, sourceTopic, group)
}

func TestProducerUsesAggregateKeyWithDeterministicFallback(t *testing.T) {
	broker := brokerAddress(t)
	topic := brokerTopic(t, broker)
	writeBrokerMessage(t, broker, topic, []byte(`{"probe":true}`))
	producer := NewProducer([]string{broker}, topic)
	defer producer.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	rideID := uuid.NewString()
	for _, event := range []appevents.Envelope{
		{ID: uuid.NewString(), Type: "ride.requested", Aggregate: rideID},
		{ID: uuid.NewString(), Type: "driver.online"},
	} {
		if err := producer.Publish(ctx, event); err != nil {
			t.Fatal(err)
		}
	}
	reader := segmentkafka.NewReader(segmentkafka.ReaderConfig{Brokers: []string{broker}, Topic: topic, Partition: 0, MaxWait: 100 * time.Millisecond})
	defer reader.Close()
	if err := reader.SetOffset(segmentkafka.FirstOffset); err != nil {
		t.Fatal(err)
	}
	_ = fetchBrokerMessage(t, reader) // readiness probe
	for i, want := range []string{rideID, "driver.online"} {
		message := fetchBrokerMessage(t, reader)
		if string(message.Key) != want {
			t.Fatalf("message %d key=%q, want %q", i, message.Key, want)
		}
	}
}

func TestBrokerShutdownDuringBackoffRedelivers(t *testing.T) {
	broker := brokerAddress(t)
	sourceTopic := brokerTopic(t, broker)
	group := "stage82a-" + uuid.NewString()
	writeBrokerMessage(t, broker, sourceTopic, []byte(`{"id":"e4","type":"ride.requested"}`))
	reader := brokerReader(broker, sourceTopic, group)
	msg := fetchBrokerMessage(t, reader)
	ctx, cancel := context.WithCancel(context.Background())
	consumer := &Consumer{reader: reader}
	err := consumer.processMessage(ctx, msg, func(context.Context, []byte) error {
		cancel()
		return errors.New("temporary")
	}, RetryPolicy{MaxAttempts: 3, InitialBackoff: time.Hour, MaxBackoff: time.Hour}.normalized())
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("process after shutdown: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	replay := brokerReader(broker, sourceTopic, group)
	defer replay.Close()
	if redelivered := fetchBrokerMessage(t, replay); redelivered.Offset != msg.Offset {
		t.Fatalf("redelivered offset=%d, want %d", redelivered.Offset, msg.Offset)
	}
}

func TestBrokerDLQFailureLeavesSourceRecoverable(t *testing.T) {
	broker := brokerAddress(t)
	sourceTopic := brokerTopic(t, broker)
	group := "stage82a-" + uuid.NewString()
	writeBrokerMessage(t, broker, sourceTopic, []byte(`{"id":"e2","type":"ride.requested"}`))
	reader := brokerReader(broker, sourceTopic, group)
	msg := fetchBrokerMessage(t, reader)
	producer := NewProducer([]string{broker}, brokerTopic(t, broker))
	if err := producer.Close(); err != nil {
		t.Fatal(err)
	}
	consumer := &Consumer{reader: reader, dlqProducer: producer}
	err := consumer.processMessage(context.Background(), msg, func(context.Context, []byte) error {
		return appevents.Permanent(errors.New("invalid"))
	}, RetryPolicy{MaxAttempts: 1}.normalized())
	if err == nil {
		t.Fatal("expected DLQ publication failure")
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	replay := brokerReader(broker, sourceTopic, group)
	defer replay.Close()
	if redelivered := fetchBrokerMessage(t, replay); redelivered.Offset != msg.Offset {
		t.Fatalf("redelivered offset=%d, want %d", redelivered.Offset, msg.Offset)
	}
}

type failedCommitReader struct{ *segmentkafka.Reader }

func (r failedCommitReader) CommitMessages(context.Context, ...segmentkafka.Message) error {
	return fmt.Errorf("simulated lost commit acknowledgement")
}

func TestBrokerCommitFailureReplaysIdempotently(t *testing.T) {
	broker := brokerAddress(t)
	sourceTopic := brokerTopic(t, broker)
	group := "stage82a-" + uuid.NewString()
	writeBrokerMessage(t, broker, sourceTopic, []byte(`{"id":"e3","type":"ride.requested"}`))
	reader := brokerReader(broker, sourceTopic, group)
	msg := fetchBrokerMessage(t, reader)
	effects := 0
	processed := false
	handler := func(context.Context, []byte) error {
		if !processed {
			effects++
			processed = true
		}
		return nil
	}
	consumer := &Consumer{reader: failedCommitReader{reader}}
	if err := consumer.processMessage(context.Background(), msg, handler, RetryPolicy{MaxAttempts: 1}.normalized()); err == nil {
		t.Fatal("expected commit error")
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	replay := brokerReader(broker, sourceTopic, group)
	replayed := fetchBrokerMessage(t, replay)
	if replayed.Offset != msg.Offset {
		t.Fatalf("offset=%d, want %d", replayed.Offset, msg.Offset)
	}
	consumer.reader = replay
	if err := consumer.processMessage(context.Background(), replayed, handler, RetryPolicy{MaxAttempts: 1}.normalized()); err != nil {
		t.Fatal(err)
	}
	if effects != 1 {
		t.Fatalf("business effects=%d, want 1", effects)
	}
	if err := replay.Close(); err != nil {
		t.Fatal(err)
	}
	assertNoRedelivery(t, broker, sourceTopic, group)
}
