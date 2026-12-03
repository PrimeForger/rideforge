package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/lib/pq"
	segmentkafka "github.com/segmentio/kafka-go"
)

type testReader struct {
	mu        sync.Mutex
	message   segmentkafka.Message
	fetched   bool
	commits   int
	commitErr error
	order     *[]string
	onCommit  func()
}

func (r *testReader) FetchMessage(ctx context.Context) (segmentkafka.Message, error) {
	r.mu.Lock()
	if !r.fetched {
		r.fetched = true
		msg := r.message
		r.mu.Unlock()
		return msg, nil
	}
	r.mu.Unlock()
	<-ctx.Done()
	return segmentkafka.Message{}, ctx.Err()
}

func (r *testReader) CommitMessages(_ context.Context, _ ...segmentkafka.Message) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.commits++
	if r.order != nil {
		*r.order = append(*r.order, "commit")
	}
	if r.onCommit != nil {
		r.onCommit()
	}
	return r.commitErr
}

func (r *testReader) Close() error { return nil }

type testPublisher struct {
	err   error
	data  []byte
	order *[]string
}

func (p *testPublisher) PublishRaw(_ context.Context, _ string, data []byte) error {
	if p.order != nil {
		*p.order = append(*p.order, "dlq")
	}
	p.data = append([]byte(nil), data...)
	return p.err
}

func testMessage() segmentkafka.Message {
	return segmentkafka.Message{Topic: "ride.events", Partition: 2, Offset: 42, Key: []byte("key"), Value: []byte(`{"id":"e1","type":"ride.requested"}`)}
}

func TestConsumerSuccessAndRetry(t *testing.T) {
	reader := &testReader{message: testMessage()}
	producer := &testPublisher{}
	consumer := &Consumer{reader: reader, dlqProducer: producer, retry: RetryPolicy{MaxAttempts: 3, InitialBackoff: time.Millisecond, MaxBackoff: time.Millisecond}}
	ctx, cancel := context.WithCancel(context.Background())
	reader.onCommit = cancel
	attempts := 0
	err := consumer.Consume(ctx, func(context.Context, []byte) error {
		attempts++
		if attempts == 2 {
			return nil
		}
		return errors.New("temporary")
	})
	if err != nil || attempts != 2 || reader.commits != 1 || len(producer.data) != 0 {
		t.Fatalf("err=%v attempts=%d commits=%d dlq=%d", err, attempts, reader.commits, len(producer.data))
	}
}

func TestConsumerDLQBeforeCommit(t *testing.T) {
	order := []string{}
	reader := &testReader{message: testMessage(), order: &order}
	producer := &testPublisher{order: &order}
	consumer := &Consumer{reader: reader, dlqProducer: producer, retry: RetryPolicy{MaxAttempts: 2, InitialBackoff: time.Millisecond, MaxBackoff: time.Millisecond}}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	reader.onCommit = cancel
	attempts := 0
	err := consumer.Consume(ctx, func(context.Context, []byte) error { attempts++; return errors.New("failed") })
	if err != nil || attempts != 2 || reader.commits != 1 || len(order) < 2 || order[0] != "dlq" || order[1] != "commit" {
		t.Fatalf("err=%v attempts=%d commits=%d order=%v", err, attempts, reader.commits, order)
	}
	var record DLQRecord
	if err := json.Unmarshal(producer.data, &record); err != nil {
		t.Fatal(err)
	}
	if record.OriginalTopic != "ride.events" || record.Partition != 2 || record.Offset != 42 || string(record.OriginalPayload) != string(reader.message.Value) || record.Attempts != 2 {
		t.Fatalf("bad DLQ record: %+v", record)
	}
}

func TestConsumerDLQFailureDoesNotCommit(t *testing.T) {
	reader := &testReader{message: testMessage()}
	consumer := &Consumer{reader: reader, dlqProducer: &testPublisher{err: errors.New("broker down")}, retry: RetryPolicy{MaxAttempts: 1}}
	err := consumer.Consume(context.Background(), func(context.Context, []byte) error { return errors.New("handler") })
	if err == nil || reader.commits != 0 {
		t.Fatalf("err=%v commits=%d", err, reader.commits)
	}
}

func TestConsumerPermanentFailureSkipsRetry(t *testing.T) {
	reader := &testReader{message: testMessage(), commitErr: errors.New("rebalance")}
	producer := &testPublisher{}
	consumer := &Consumer{reader: reader, dlqProducer: producer, retry: RetryPolicy{MaxAttempts: 5}}
	attempts := 0
	err := consumer.Consume(context.Background(), func(context.Context, []byte) error { attempts++; return appevents.Permanent(errors.New("invalid")) })
	if err == nil || attempts != 1 || reader.commits != 1 {
		t.Fatalf("err=%v attempts=%d commits=%d", err, attempts, reader.commits)
	}
	var record DLQRecord
	if err := json.Unmarshal(producer.data, &record); err != nil {
		t.Fatal(err)
	}
	if record.FailureCategory != "permanent" {
		t.Fatalf("category=%q", record.FailureCategory)
	}
}

func TestConsumerCancellationDuringBackoff(t *testing.T) {
	reader := &testReader{message: testMessage()}
	consumer := &Consumer{reader: reader, dlqProducer: &testPublisher{}, retry: RetryPolicy{MaxAttempts: 3, InitialBackoff: time.Hour, MaxBackoff: time.Hour}}
	ctx, cancel := context.WithCancel(context.Background())
	err := consumer.Consume(ctx, func(context.Context, []byte) error { cancel(); return errors.New("temporary") })
	if err != nil || reader.commits != 0 {
		t.Fatalf("err=%v commits=%d", err, reader.commits)
	}
}

func TestFailureCategory(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{appevents.Permanent(errors.New("invalid")), "permanent"},
		{context.DeadlineExceeded, "transient"},
		{&pq.Error{Code: "40P01"}, "transient"},
		{errors.New("unclassified handler failure"), "unknown"},
	} {
		if got := failureCategory(tc.err); got != tc.want {
			t.Fatalf("error=%v category=%s, want %s", tc.err, got, tc.want)
		}
	}
}
