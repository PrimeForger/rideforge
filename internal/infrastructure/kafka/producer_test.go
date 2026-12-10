package kafka

import (
	segmentkafka "github.com/segmentio/kafka-go"
	"testing"
	"time"
)

func TestProducerSynchronousImmediateConfiguration(t *testing.T) {
	p := NewProducer([]string{"localhost:9092"}, "test")
	defer p.Close()
	if p.writer.BatchSize != 1 {
		t.Fatalf("batch size=%d; synchronous one-event publication must flush without a timer", p.writer.BatchSize)
	}
	if p.writer.Async || p.writer.RequiredAcks != segmentkafka.RequireAll || p.writer.WriteTimeout != 10*time.Second {
		t.Fatal("durability or deadline changed")
	}
	if _, ok := p.writer.Balancer.(*segmentkafka.Hash); !ok {
		t.Fatal("aggregate partitioning changed")
	}
}
