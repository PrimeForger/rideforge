package postgres_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/application"
	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/application/matching"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	kafkainfra "github.com/ashadashraf/ride-hail-app/internal/infrastructure/kafka"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	redisinfra "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	segmentkafka "github.com/segmentio/kafka-go"
	"go.uber.org/zap"
)

type crashCheckpointLocker struct {
	ports.DriverLocker
	marker string
}

func (l crashCheckpointLocker) Reserve(ctx context.Context, id, owner uuid.UUID) (bool, error) {
	ok, err := l.DriverLocker.Reserve(ctx, id, owner)
	if err != nil || !ok {
		return ok, err
	}
	if err := os.WriteFile(l.marker, []byte(owner.String()), 0600); err != nil {
		return false, err
	}
	<-ctx.Done()
	return false, ctx.Err()
}

type crashCheckpointTx struct {
	ports.TransactionManager
	marker string
}

func (m crashCheckpointTx) WithinTx(ctx context.Context, fn func(*sql.Tx) error) error {
	if err := m.TransactionManager.WithinTx(ctx, fn); err != nil {
		return err
	}
	if err := os.WriteFile(m.marker, []byte("committed before handler return"), 0600); err != nil {
		return err
	}
	<-ctx.Done()
	return ctx.Err()
}

func crashMatchingRouter(db *sql.DB, locker ports.DriverLocker, tx ports.TransactionManager, driver uuid.UUID) *application.EventRouter {
	geo := postgres.NewPostGISResolver(db)
	cfg := config.Load()
	engine := application.NewMatchingEngine(postgres.NewDriverRepository(db), locker, postgres.NewOutboxRepository(db), geo, postgres.NewServiceAreaPolicyRepository(geo), postgres.NewDriverAuthorizationRepository(db), outcomeDiscovery{}, outcomePipeline{ids: []uuid.UUID{driver}}, cfg, matching.NewRetryPolicy(cfg.MatchingRetry), zap.NewNop())
	return application.NewEventRouter(tx, postgres.NewProcessedEventRepository(db), nil, engine, nil, nil, nil, nil, nil, nil, nil, zap.NewNop())
}

func TestMatchingCrashProcessHelper(t *testing.T) {
	mode := os.Getenv("STAGE85C_MATCH_CRASH_MODE")
	if mode == "" {
		t.Skip("bounded application subprocess helper")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
	defer cancel()
	db, err := postgres.NewDB(ctx, os.Getenv("RIDEFORGE_TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rc, err := redisinfra.NewClient(os.Getenv("RIDEFORGE_TEST_REDIS_ADDR"))
	if err != nil {
		t.Fatal(err)
	}
	defer rc.GetRaw().Close()
	var event appevents.Envelope
	if err := json.Unmarshal([]byte(os.Getenv("STAGE85C_MATCH_CRASH_EVENT")), &event); err != nil {
		t.Fatal(err)
	}
	driver := uuid.MustParse(os.Getenv("STAGE85C_MATCH_CRASH_DRIVER"))
	var locker ports.DriverLocker = redisinfra.NewRedisDriverLocker(rc, redisinfra.DriverLockerOptions{LockTTL: 20 * time.Second})
	var tx ports.TransactionManager = postgres.NewTxManager(db)
	if mode == "after_reservation" {
		locker = crashCheckpointLocker{locker, os.Getenv("STAGE85C_MATCH_CRASH_MARKER")}
	} else if mode == "after_commit" {
		tx = crashCheckpointTx{tx, os.Getenv("STAGE85C_MATCH_CRASH_MARKER")}
	} else if mode != "replay" {
		t.Fatal("invalid crash checkpoint")
	}
	broker := strings.Split(os.Getenv("RIDEFORGE_TEST_KAFKA_BROKERS"), ",")[0]
	topic, group := os.Getenv("STAGE85C_MATCH_CRASH_TOPIC"), os.Getenv("STAGE85C_MATCH_CRASH_GROUP")
	dlq := kafkainfra.NewProducer([]string{broker}, topic+"-dlq")
	defer dlq.Close()
	consumer := kafkainfra.NewConsumer([]string{broker}, topic, group, dlq)
	defer consumer.Close()
	router := crashMatchingRouter(db, locker, tx, driver)
	if err := consumer.Consume(ctx, func(c context.Context, payload []byte) error {
		var delivered appevents.Envelope
		if err := json.Unmarshal(payload, &delivered); err != nil {
			return err
		}
		if delivered.ID != event.ID {
			return fmt.Errorf("unexpected crash-fixture source event")
		}
		return router.Handle(c, delivered)
	}); err != nil {
		t.Fatal(err)
	}
}

// Actual OS deaths in an independently running production Kafka consumer/router
// with real PostgreSQL/Redis adapters. Candidate order is a deterministic fixture;
// the separately deployed role tests cover the full geographic discovery path.
func TestMatchingProcessDeathAtReservationAndCommit(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("Redis required")
		}
		t.Skip("Redis not configured")
	}
	broker := strings.Split(os.Getenv("RIDEFORGE_TEST_KAFKA_BROKERS"), ",")[0]
	if broker == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_KAFKA_TESTS") == "1" {
			t.Fatal("Kafka required")
		}
		t.Skip("Kafka not configured")
	}
	rc, err := redisinfra.NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.GetRaw().Close()
	locker := redisinfra.NewRedisDriverLocker(rc, redisinfra.DriverLockerOptions{LockTTL: 20 * time.Second})
	for _, mode := range []string{"after_reservation", "after_commit"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
			defer cancel()
			rideID, driver, eventID := uuid.New(), uuid.New(), uuid.New()
			insertDispatchRide(t, db, rideID, ride.StatusMatching, nil)
			insertDispatchDriver(t, db, driver, "ONLINE")
			event := appevents.Envelope{ID: eventID.String(), Type: "matching.started", Aggregate: rideID.String(), Data: map[string]any{"ride_id": rideID, "matching_generation": 0}}
			data, _ := json.Marshal(event)
			marker := filepath.Join(t.TempDir(), "checkpoint")
			topic, group := "stage85c-crash-"+uuid.NewString(), "stage85c-crash-"+uuid.NewString()
			conn, err := segmentkafka.DialContext(ctx, "tcp", broker)
			if err != nil {
				t.Fatal(err)
			}
			_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
			if err := conn.CreateTopics(segmentkafka.TopicConfig{Topic: topic, NumPartitions: 1, ReplicationFactor: 1}, segmentkafka.TopicConfig{Topic: topic + "-dlq", NumPartitions: 1, ReplicationFactor: 1}); err != nil {
				t.Fatal(err)
			}
			_ = conn.Close()
			t.Cleanup(func() {
				cleanup, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				c, err := segmentkafka.DialContext(cleanup, "tcp", broker)
				if err == nil {
					_ = c.SetDeadline(time.Now().Add(5 * time.Second))
					_ = c.DeleteTopics(topic, topic+"-dlq")
					_ = c.Close()
				}
			})
			metadataCtx, ready := context.WithTimeout(ctx, 5*time.Second)
			for _, name := range []string{topic, topic + "-dlq"} {
				for {
					leader, err := segmentkafka.DialLeader(metadataCtx, "tcp", broker, name, 0)
					if err == nil {
						_ = leader.Close()
						break
					}
					select {
					case <-metadataCtx.Done():
						ready()
						t.Fatal("crash fixture topic leader not ready")
					case <-time.After(20 * time.Millisecond):
					}
				}
			}
			ready()
			producer := kafkainfra.NewProducer([]string{broker}, topic)
			// The production writer shares a metadata transport. A direct leader
			// lookup does not refresh that transport's cached newly-created topics.
			// Retry only explicit metadata rejection during fixture setup.
			publishCtx, stopPublish := context.WithTimeout(ctx, 10*time.Second)
			for {
				err := producer.PublishRaw(publishCtx, rideID.String(), data)
				if err == nil {
					break
				}
				if !errors.Is(err, segmentkafka.UnknownTopicOrPartition) && !errors.Is(err, segmentkafka.LeaderNotAvailable) {
					stopPublish()
					_ = producer.Close()
					t.Fatal(err)
				}
				select {
				case <-publishCtx.Done():
					stopPublish()
					_ = producer.Close()
					t.Fatalf("fixture metadata did not refresh: %v", err)
				case <-time.After(100 * time.Millisecond):
				}
			}
			stopPublish()
			_ = producer.Close()
			spawn := func(mode string) *exec.Cmd {
				t.Helper()
				child := exec.Command(os.Args[0], "-test.run=^TestMatchingCrashProcessHelper$", "-test.timeout=90s")
				child.Env = append(os.Environ(), "STAGE85C_MATCH_CRASH_MODE="+mode, "STAGE85C_MATCH_CRASH_EVENT="+string(data), "STAGE85C_MATCH_CRASH_DRIVER="+driver.String(), "STAGE85C_MATCH_CRASH_MARKER="+marker, "STAGE85C_MATCH_CRASH_TOPIC="+topic, "STAGE85C_MATCH_CRASH_GROUP="+group)
				if err := child.Start(); err != nil {
					t.Fatal(err)
				}
				return child
			}
			offset := func() int64 {
				t.Helper()
				c, cancel := context.WithTimeout(ctx, 2*time.Second)
				defer cancel()
				client := &segmentkafka.Client{Addr: segmentkafka.TCP(broker), Timeout: 2 * time.Second}
				r, err := client.OffsetFetch(c, &segmentkafka.OffsetFetchRequest{GroupID: group, Topics: map[string][]int{topic: {0}}})
				if err != nil || r.Error != nil || len(r.Topics[topic]) != 1 || r.Topics[topic][0].Error != nil {
					t.Fatalf("offset read failed: %v", err)
				}
				return r.Topics[topic][0].CommittedOffset
			}
			child := spawn(mode)
			defer func() { _ = child.Process.Kill(); _ = child.Wait() }()
			for {
				if _, err := os.Stat(marker); err == nil {
					break
				}
				select {
				case <-ctx.Done():
					t.Fatal("child checkpoint timeout")
				case <-time.After(20 * time.Millisecond):
				}
			}
			if offset() >= 1 {
				t.Fatal("source offset committed before checkpoint completed")
			}
			if err := child.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = child.Wait()
			counts := func() (int, int, int, int, error) {
				var generation, offers, markers, events int
				err := db.QueryRowContext(ctx, `SELECT dispatch_attempt,(SELECT count(*) FROM ride_driver_offers WHERE ride_id=$1),(SELECT count(*) FROM processed_events WHERE event_id=$2),(SELECT count(*) FROM outbox_events WHERE aggregate_id=$1) FROM rides WHERE id=$1`, rideID, eventID).Scan(&generation, &offers, &markers, &events)
				return generation, offers, markers, events, err
			}
			generation, offers, markers, events, err := counts()
			if err != nil {
				t.Fatal(err)
			}
			if mode == "after_reservation" {
				if generation != 0 || offers != 0 || markers != 0 || events != 0 {
					t.Fatalf("killed transaction survived: %d/%d/%d/%d", generation, offers, markers, events)
				}
				old, err := os.ReadFile(marker)
				if err != nil {
					t.Fatal(err)
				}
				oldOwner := uuid.MustParse(string(old))
				if ok, err := locker.Reserve(ctx, driver, uuid.New()); err != nil || ok {
					t.Fatalf("crashed owner was not retained: %v/%v", ok, err)
				}
				// Honor the actual 20-second production TTL; do not edit Redis time.
				for rc.GetRaw().Exists(ctx, "driver:lock:"+driver.String()).Val() != 0 {
					select {
					case <-ctx.Done():
						t.Fatal("reservation TTL did not recover")
					case <-time.After(100 * time.Millisecond):
					}
				}
				replacement := spawn("replay")
				defer func() { _ = replacement.Process.Kill(); _ = replacement.Wait() }()
				for offset() < 1 {
					select {
					case <-ctx.Done():
						t.Fatal("Kafka replay did not commit")
					case <-time.After(100 * time.Millisecond):
					}
				}
				if ok, err := locker.Release(ctx, driver, oldOwner); err != nil || ok {
					t.Fatalf("old owner released replacement: %v/%v", ok, err)
				}
			} else if generation != 1 || offers != 1 || markers != 1 || events != 1 {
				t.Fatalf("committed work missing: %d/%d/%d/%d", generation, offers, markers, events)
			}
			if mode == "after_commit" {
				replacement := spawn("replay")
				defer func() { _ = replacement.Process.Kill(); _ = replacement.Wait() }()
				for offset() < 1 {
					select {
					case <-ctx.Done():
						t.Fatal("committed event replay did not commit offset")
					case <-time.After(100 * time.Millisecond):
					}
				}
			}
			generation, offers, markers, events, err = counts()
			if err != nil || generation != 1 || offers != 1 || markers != 1 || events != 1 {
				t.Fatalf("Kafka replay failed to recover business work: %d/%d/%d/%d/%v", generation, offers, markers, events, err)
			}
			dlq, err := segmentkafka.DialLeader(ctx, "tcp", broker, topic+"-dlq", 0)
			if err != nil {
				t.Fatal(err)
			}
			_ = dlq.SetDeadline(time.Now().Add(2 * time.Second))
			last, err := dlq.ReadLastOffset()
			_ = dlq.Close()
			if err != nil || last != 0 {
				t.Fatalf("crash recovery reached DLQ: end offset=%d/%v", last, err)
			}
			router := crashMatchingRouter(db, locker, postgres.NewTxManager(db), driver)
			if err := router.Handle(ctx, event); err != nil {
				t.Fatal(err)
			}
			event.ID = uuid.NewString()
			if err := router.Handle(ctx, event); err != nil {
				t.Fatal(err)
			}
			generation, offers, markers, events, err = counts()
			if err != nil || generation != 1 || offers != 1 || markers != 1 || events != 1 {
				t.Fatal(fmt.Sprintf("unsafe replay %d/%d/%d/%d/%v", generation, offers, markers, events, err))
			}
			t.Cleanup(func() {
				cleanup, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				_, _ = db.ExecContext(cleanup, `DELETE FROM processed_events WHERE event_id IN ($1,$2)`, eventID, event.ID)
				_ = rc.GetRaw().Del(cleanup, "driver:lock:"+driver.String()).Err()
			})
		})
	}
}
