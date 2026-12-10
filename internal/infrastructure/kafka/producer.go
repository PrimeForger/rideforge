package kafka

import (
	"context"
	"encoding/json"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/segmentio/kafka-go"
)

type Producer struct {
	writer *kafka.Writer
}

func NewProducer(brokers []string, topic string) *Producer {
	return &Producer{
		writer: &kafka.Writer{
			Addr:         kafka.TCP(brokers...),
			Topic:        topic,
			Balancer:     &kafka.Hash{},
			RequiredAcks: kafka.RequireAll,
			Async:        false,
			// The relay awaits one event at a time. Fill the batch immediately
			// instead of waiting for kafka-go's incomplete-batch flush timer.
			BatchSize:    1,
			WriteTimeout: 10 * time.Second,
		},
	}
}

func (p *Producer) Publish(ctx context.Context, event events.Envelope) error {
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}

	key := event.Aggregate
	if key == "" {
		key = event.Type
	}
	return p.writer.WriteMessages(ctx, kafka.Message{
		Key:   []byte(key),
		Value: data,
		Time:  time.Now(),
	})
}

func (p *Producer) PublishRaw(ctx context.Context, key string, value []byte) error {
	return p.writer.WriteMessages(ctx, kafka.Message{
		Key:   []byte(key),
		Value: value,
		Time:  time.Now(),
	})
}

func (p *Producer) Close() error {
	return p.writer.Close()
}
