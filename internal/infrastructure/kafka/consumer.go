package kafka

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/google/uuid"
	"github.com/lib/pq"
	segmentkafka "github.com/segmentio/kafka-go"
)

type messageReader interface {
	FetchMessage(context.Context) (segmentkafka.Message, error)
	CommitMessages(context.Context, ...segmentkafka.Message) error
	Close() error
}

type rawPublisher interface {
	PublishRaw(context.Context, string, []byte) error
}

type RetryPolicy struct {
	MaxAttempts    int
	InitialBackoff time.Duration
	MaxBackoff     time.Duration
}

func (p RetryPolicy) normalized() RetryPolicy {
	if p.MaxAttempts < 1 {
		p.MaxAttempts = 3
	}
	if p.InitialBackoff <= 0 {
		p.InitialBackoff = 100 * time.Millisecond
	}
	if p.MaxBackoff < p.InitialBackoff {
		p.MaxBackoff = p.InitialBackoff
	}
	return p
}

// DLQRecord retains exact source bytes; JSON encodes byte slices as base64.
type DLQRecord struct {
	OriginalTopic   string    `json:"original_topic"`
	Partition       int       `json:"partition"`
	Offset          int64     `json:"offset"`
	OriginalKey     []byte    `json:"original_key"`
	OriginalPayload []byte    `json:"original_payload"`
	EventID         string    `json:"event_id,omitempty"`
	EventType       string    `json:"event_type,omitempty"`
	FailureCategory string    `json:"failure_category"`
	Attempts        int       `json:"attempts"`
	Error           string    `json:"error"`
	FailedAt        time.Time `json:"failed_at"`
}

type Consumer struct {
	reader      messageReader
	dlqProducer rawPublisher
	retry       RetryPolicy
}

func NewConsumer(brokers []string, topic, groupID string, dlq *Producer, policies ...RetryPolicy) *Consumer {
	policy := RetryPolicy{}.normalized()
	if len(policies) != 0 {
		policy = policies[0].normalized()
	}
	return &Consumer{
		reader: segmentkafka.NewReader(segmentkafka.ReaderConfig{
			Brokers: brokers,
			Topic:   topic,
			GroupID: groupID,
		}),
		dlqProducer: dlq,
		retry:       policy,
	}
}

func (c *Consumer) Consume(ctx context.Context, handler func(context.Context, []byte) error) error {
	policy := c.retry.normalized()
	for {
		if ctx.Err() != nil {
			return nil
		}
		msg, err := c.reader.FetchMessage(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("fetch Kafka message: %w", err)
		}
		if err := c.processMessage(ctx, msg, handler, policy); err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
	}
}

func (c *Consumer) processMessage(ctx context.Context, msg segmentkafka.Message, handler func(context.Context, []byte) error, policy RetryPolicy) error {
	start := time.Now()
	eventID, eventType := eventMetadata(msg.Value)
	metricType := metricEventType(eventType)
	defer func() {
		observability.KafkaEventProcessingDurationSeconds.WithLabelValues(metricType).Observe(time.Since(start).Seconds())
	}()
	var handlerErr error
	attempts := 0
	for attempts < policy.MaxAttempts {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		attempts++
		handlerStarted := time.Now()
		handlerErr = handler(ctx, msg.Value)
		observability.KafkaHandlerDurationSeconds.WithLabelValues(metricType).Observe(time.Since(handlerStarted).Seconds())
		if handlerErr == nil {
			observability.KafkaEventsProcessedTotal.WithLabelValues(metricType, "success").Inc()
			return c.commit(ctx, msg)
		}
		observability.KafkaEventsProcessedTotal.WithLabelValues(metricType, "error").Inc()
		if appevents.IsPermanent(handlerErr) || attempts == policy.MaxAttempts {
			break
		}
		observability.KafkaRetriesTotal.WithLabelValues(metricType).Inc()
		if err := waitBackoff(ctx, policy, attempts); err != nil {
			return err
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	category := failureCategory(handlerErr)
	if category != "permanent" {
		observability.KafkaRetryExhaustionsTotal.WithLabelValues(metricType).Inc()
	}
	record := DLQRecord{
		OriginalTopic: msg.Topic, Partition: msg.Partition, Offset: msg.Offset,
		OriginalKey: msg.Key, OriginalPayload: msg.Value, EventID: eventID, EventType: eventType,
		FailureCategory: category, Attempts: attempts, Error: boundedError(handlerErr), FailedAt: time.Now().UTC(),
	}
	data, err := json.Marshal(record)
	if err != nil {
		return fmt.Errorf("encode DLQ record at %s/%d/%d: %w", msg.Topic, msg.Partition, msg.Offset, err)
	}
	if c.dlqProducer == nil {
		return errors.New("DLQ producer is not configured")
	}
	key := fmt.Sprintf("%s/%d/%d", msg.Topic, msg.Partition, msg.Offset)
	if err := c.dlqProducer.PublishRaw(ctx, key, data); err != nil {
		observability.KafkaDLQPublicationsTotal.WithLabelValues("error").Inc()
		return fmt.Errorf("publish DLQ at %s: %w", key, err)
	}
	observability.KafkaDLQPublicationsTotal.WithLabelValues("success").Inc()
	logID := ""
	if parsed, err := uuid.Parse(eventID); err == nil {
		logID = parsed.String()
	}
	log.Printf("Kafka event handed to DLQ: topic=%s partition=%d offset=%d event_id=%s category=%s attempts=%d", msg.Topic, msg.Partition, msg.Offset, logID, category, attempts)
	return c.commit(ctx, msg)
}

func (c *Consumer) commit(ctx context.Context, msg segmentkafka.Message) error {
	if err := c.reader.CommitMessages(ctx, msg); err != nil {
		observability.KafkaOffsetCommitFailuresTotal.Inc()
		return fmt.Errorf("commit Kafka offset at %s/%d/%d: %w", msg.Topic, msg.Partition, msg.Offset, err)
	}
	return nil
}

func waitBackoff(ctx context.Context, policy RetryPolicy, attempts int) error {
	delay := policy.InitialBackoff
	for i := 1; i < attempts && delay < policy.MaxBackoff; i++ {
		if delay > policy.MaxBackoff/2 {
			delay = policy.MaxBackoff
		} else {
			delay *= 2
		}
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func eventMetadata(payload []byte) (string, string) {
	var e struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}
	if json.Unmarshal(payload, &e) != nil {
		return "", ""
	}
	return e.ID, e.Type
}

func metricEventType(eventType string) string {
	switch eventType {
	case "ride.requested", "matching.started", "matching.retry", "driver.accepted", "driver.rejected", "ride.accepted", "ride.matching_failed", "driver.online", "driver.offline", "driver.offered", "driver.offer.acked", "driver.rejected.processed", "driver.timeout.processed", "driver.push_token.updated":
		return eventType
	default:
		return "unknown"
	}
}

func failureCategory(err error) string {
	if appevents.IsPermanent(err) {
		return "permanent"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "transient"
	}
	var networkError net.Error
	if errors.As(err, &networkError) {
		return "transient"
	}
	var databaseError *pq.Error
	if errors.As(err, &databaseError) {
		code := string(databaseError.Code)
		if len(code) >= 2 && (code[:2] == "08" || code[:2] == "40" || code[:2] == "53") {
			return "transient"
		}
		if code == "57P01" || code == "57P02" || code == "57P03" {
			return "transient"
		}
	}
	return "unknown"
}

func boundedError(err error) string {
	if err == nil {
		return ""
	}
	message := err.Error()
	if len(message) > 512 {
		return message[:512]
	}
	return message
}

func (c *Consumer) Close() error { return c.reader.Close() }
