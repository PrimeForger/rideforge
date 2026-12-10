package kafka

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"sync"
	"testing"
	"time"
)

// Controlled comparison uses the same pinned writer and broker, with exact
// broker reads confirming that successful calls actually acknowledged records.
func TestProducerBatchingLatency(t *testing.T) {
	broker := brokerAddress(t)
	topic := brokerTopic(t, broker)
	type sample struct {
		Configuration string    `json:"configuration"`
		CallsMS       []float64 `json:"calls_ms"`
		QueueMeanMS   float64   `json:"queue_mean_ms"`
		RequestMeanMS float64   `json:"request_mean_ms"`
	}
	var samples []sample
	for _, batch := range []int{100, 1} {
		p := NewProducer([]string{broker}, topic)
		p.writer.BatchSize = batch
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		for {
			if err := p.PublishRaw(ctx, "warmup", []byte("warmup")); err == nil {
				break
			}
			select {
			case <-ctx.Done():
				t.Fatal("writer metadata did not converge before warmup deadline")
			case <-time.After(20 * time.Millisecond):
			}
		}
		_ = p.writer.Stats()
		result := sample{Configuration: map[int]string{100: "baseline_batch_100", 1: "single_message_batch"}[batch]}
		for i := 0; i < 5; i++ {
			start := time.Now()
			if err := p.PublishRaw(ctx, "aggregate", []byte("sequential")); err != nil {
				t.Fatal(err)
			}
			result.CallsMS = append(result.CallsMS, float64(time.Since(start))/float64(time.Millisecond))
		}
		stats := p.writer.Stats()
		result.QueueMeanMS = float64(stats.BatchQueueTime.Avg) / float64(time.Millisecond)
		result.RequestMeanMS = float64(stats.WriteTime.Avg) / float64(time.Millisecond)
		var wg sync.WaitGroup
		errs := make(chan error, 4)
		for i := 0; i < 4; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				errs <- p.PublishRaw(ctx, "independent-"+strconv.Itoa(i), []byte("concurrent"))
			}(i)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := p.Close(); err != nil {
			t.Fatal(err)
		}
		cancel()
		samples = append(samples, result)
	}
	reader := brokerReader(broker, topic, "latency-verify")
	defer reader.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	for i := 0; i < 20; i++ {
		if _, err := reader.FetchMessage(ctx); err != nil {
			t.Fatal(err)
		}
	}
	data, err := json.MarshalIndent(samples, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	t.Log(string(data))
	if path := os.Getenv("PRODUCER_LATENCY_RESULT"); path != "" {
		if err := os.WriteFile(path, append(data, '\n'), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if samples[1].QueueMeanMS >= samples[0].QueueMeanMS/2 {
		t.Fatal("single-message batching did not remove measured queue wait")
	}
}
