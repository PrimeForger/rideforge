# Kafka Event Streaming Adapter (`internal/infrastructure/kafka`)

## Purpose
Publishes RideForge event envelopes and consumes `ride.events` through a Kafka/Redpanda consumer group with bounded retries and DLQ handoff.

## Public Interface
`NewProducer`, `Producer.Publish`, `Producer.PublishRaw`, `Producer.Close`, `NewConsumer`, `Consumer.Consume`, `Consumer.Close`, `RetryPolicy`, and `DLQRecord`.

## Dependencies
`segmentio/kafka-go`, `internal/application/events`, and `internal/infrastructure/observability`.

## Invariants & Gotchas
The bounded event metric allowlist includes ride.matching_failed. Normal matching business decisions return success only after their PostgreSQL transaction commits; actual dependency errors retain the existing retry/DLQ protocol.
`Producer.Publish` keys messages by the envelope aggregate, with event type as fallback if absent. `PublishRaw` uses its supplied key, allowing the outbox relay to use aggregate UUID and the DLQ to keep its source-position key. The hash balancer keeps one aggregate on one partition within a topic while its partition count is stable. Writes are synchronous with `RequireAll` acknowledgement and a ten-second write timeout. `FetchMessage` never auto-commits. The consumer processes one fetched message at a time and synchronously commits its offset only after successful handling or a successful synchronous `RequireAll` DLQ write. It stops on DLQ publication or offset-commit failure; the source message is replayable. The first attempt counts toward `MaxAttempts`. Permanent errors skip retries; other errors use capped, cancellation-aware backoff before DLQ. `DLQRecord` retains exact source key/payload bytes as base64 JSON, and its producer key is source topic/partition/offset for duplicate detection. A lost DLQ write acknowledgement or source commit acknowledgement can produce a duplicate DLQ record; broker replication and retention determine durability. Metric event types are restricted to known values; raw `driver.timeout` is unsupported because expiration is produced by the PostgreSQL worker.
`KafkaHandlerDurationSeconds` times each handler attempt before offset commit; `KafkaEventProcessingDurationSeconds` includes retry and commit work after fetch. Neither measures time waiting on the broker before fetch.

The producer sets `BatchSize=1` to avoid the pinned kafka-go v0.4.50 one-second incomplete-batch wait on sequential writes. Async remains false, RequireAll and ten-second write timeout are unchanged, and the same writer is reused. BatchBytes and BatchTimeout retain library defaults (1 MiB and one second); the one-message threshold triggers immediate submission. The relay publication metric times the entire synchronous call, including queueing, metadata, acknowledgement and retries, rather than network time alone. The controlled real-broker test records writer queue and request timings separately.

## Human-Approval Required
No.

## Related ADRs
ADR-0005 (Event-Driven Architecture), ADR-0006 (Kafka / Redpanda), ADR-0013 (Dead Letter Queue Strategy), ADR-0020 (Idempotency).

## Known Issues / Tech Debt
DLQ replay and deduplication are operator procedures; no automatic replay tool exists. A single message undergoing retry or DLQ backpressure pauses this consumer loop. Kafka topic replication must be configured for the deployment's durability target.
