package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	appevents "github.com/ashadashraf/ride-hail-app/internal/application/events"
	"github.com/ashadashraf/ride-hail-app/internal/bootstrap"
	"github.com/ashadashraf/ride-hail-app/internal/config"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/kafka"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/outbox"
	redisadapter "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	httptransport "github.com/ashadashraf/ride-hail-app/internal/transport/http"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	segmentkafka "github.com/segmentio/kafka-go"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.uber.org/zap"
)

func main() { os.Exit(run()) }

func run() int {
	c, err := bootstrap.NewContainer()
	if err != nil {
		log.Printf("startup failed: %v", err)
		return 1
	}
	defer func() {
		if err := c.Close(); err != nil {
			c.Logger.Error("close dependencies", zap.Error(err))
		}
		_ = c.Logger.Sync()
	}()
	if c.Config.Observability.TracingEnabled {
		shutdown, err := observability.InitTracing(context.Background(), c.Config.Observability.ServiceName,
			c.Config.Observability.Environment, c.Config.Observability.OTLPEndpoint)
		if err != nil {
			c.Logger.Error("tracing startup failed", zap.Error(err))
			return 1
		}
		defer func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = shutdown(ctx)
		}()
	}
	if c.Config.Observability.MetricsEnabled {
		observability.Register()
		observability.RegisterDatabasePool(prometheus.DefaultRegisterer, c.DB)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stopProfiles, err := observability.StartProfiling(ctx, c.Config.Profiling)
	if err != nil {
		c.Logger.Error("profiling startup failed", zap.Error(err))
		return 1
	}
	defer func() {
		ctx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_ = stopProfiles(ctx)
	}()
	var ready atomic.Bool
	var wg sync.WaitGroup
	failures := make(chan error, 1)
	launch := func(name string, fn func(context.Context)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			fn(ctx)
			if ctx.Err() == nil {
				select {
				case failures <- fmt.Errorf("%s exited unexpectedly", name):
				default:
				}
			}
		}()
	}
	probeMux := http.NewServeMux()
	probeMux.HandleFunc("/livez", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	probeMux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if !ready.Load() || ctx.Err() != nil || (c.Config.Role == "api" && !c.OfferRouteSubscriber.Ready()) {
			http.Error(w, "unready", http.StatusServiceUnavailable)
			return
		}
		checkCtx, done := context.WithTimeout(r.Context(), time.Second)
		defer done()
		if c.DB.PingContext(checkCtx) != nil || c.RedisClient.GetRaw().Ping(checkCtx).Err() != nil ||
			(c.Config.Role == "worker" && kafkaReady(checkCtx, c.Config.KafkaBrokers) != nil) {
			http.Error(w, "dependency unavailable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
	})
	if c.Config.Observability.MetricsEnabled {
		probeMux.Handle("/metrics", promhttp.Handler())
	}
	probeListener, err := net.Listen("tcp", c.Config.ProbeAddr)
	if err != nil {
		c.Logger.Error("probe listen failed", zap.Error(err))
		return 1
	}
	probeServer := &http.Server{Handler: probeMux, ReadHeaderTimeout: 2 * time.Second}
	launch("probe listener", func(context.Context) {
		if err := probeServer.Serve(probeListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			select {
			case failures <- fmt.Errorf("probe listener: %w", err):
			default:
			}
		}
	})
	var apiServer *http.Server
	var consumer *kafka.Consumer
	if c.Config.Role == "api" {
		if err := c.OfferRouteSubscriber.Start(ctx); err != nil {
			c.Logger.Error("route subscription failed", zap.Error(err))
			cancel()
			_ = probeServer.Close()
			wg.Wait()
			return 1
		}
		launch("route subscriber", c.OfferRouteSubscriber.Run)
		mux := http.NewServeMux()
		limiter := redisadapter.NewAbuseLimiter(c.RedisClient.GetRaw())
		identityService, appVerifier, err := bootstrap.BuildIdentity(ctx, c.DB, limiter)
		if err != nil {
			c.Logger.Error("identity startup failed")
			cancel()
			c.OfferRouteSubscriber.Stop()
			_ = probeServer.Close()
			wg.Wait()
			return 1
		}
		srv := httptransport.NewServer(c.RideService, c.DriverService, c.DriverResponseCommandService,
			c.DriverLocationService, c.DriverDeviceService, c.RealtimeHub, c.GeoService, c.DriverCache,
			c.DriverSessionRegistry, c.OfferRouteSubscriber, c.OfferDeliveryReader, c.OfferDeliveryTelemetry,
			c.InstanceID, "", &c.Config.Realtime)
		srv.SetSessionRevalidator(func(ctx context.Context, raw string) (ports.Principal, error) {
			return identityService.Authenticate(ctx, raw, false, true)
		})
		srv.SetSessionSecurityObserver(bootstrap.NewSessionSecurityObserver(c.DB))
		srv.RegisterRoutes(mux)
		secured := httptransport.SecureHandler(mux, identityService, limiter, appVerifier, config.LoadIdentity().AppCheckMode)
		apiListener, err := net.Listen("tcp", c.Config.HTTPAddr)
		if err != nil {
			c.Logger.Error("API listen failed", zap.Error(err))
			cancel()
			c.OfferRouteSubscriber.Stop()
			_ = probeServer.Close()
			wg.Wait()
			return 1
		}
		apiServer = &http.Server{Handler: otelhttp.NewHandler(secured, "http.server", otelhttp.WithFilter(func(r *http.Request) bool { return r.URL.RawQuery == "" })), ReadHeaderTimeout: 5 * time.Second, MaxHeaderBytes: 16 * 1024,
			ReadTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute}
		launch("API listener", func(context.Context) {
			if err := apiServer.Serve(apiListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				select {
				case failures <- fmt.Errorf("API listener: %w", err):
				default:
				}
			}
		})
		launch("surge policy refresh", c.SurgePolicyRefreshWorker.Start)
	} else {
		consumer = kafka.NewConsumer(strings.Split(c.Config.KafkaBrokers, ","), "ride.events", c.Config.KafkaConsumerGroup,
			c.DLQProducer, kafka.RetryPolicy{MaxAttempts: c.Config.KafkaConsumer.MaxAttempts,
				InitialBackoff: c.Config.KafkaConsumer.InitialBackoff, MaxBackoff: c.Config.KafkaConsumer.MaxBackoff})
		wg.Add(1)
		go func() {
			defer wg.Done()
			tracer := otel.Tracer("kafka.consumer")
			err := consumer.Consume(ctx, func(ctx context.Context, msg []byte) error {
				var envelope appevents.Envelope
				if err := json.Unmarshal(msg, &envelope); err != nil {
					return appevents.Permanent(err)
				}
				ctx, span := tracer.Start(ctx, "event.process")
				defer span.End()
				span.SetAttributes(attribute.String("event.type", envelope.Type), attribute.String("event.id", envelope.ID),
					attribute.String("event.aggregate", envelope.Aggregate))
				if err := c.EventRouter.Handle(ctx, envelope); err != nil {
					span.RecordError(err)
					return err
				}
				return nil
			})
			if ctx.Err() == nil {
				if err == nil {
					err = errors.New("consumer exited unexpectedly")
				}
				select {
				case failures <- fmt.Errorf("Kafka consumer: %w", err):
				default:
				}
			}
		}()
		launch("heartbeat recovery", c.HeartbeatRecoveryWorker.Start)
		launch("H3 reconciliation", c.H3ReconciliationWorker.Start)
		launch("demand reconciliation", c.DemandReconciliationWorker.Start)
		launch("outbox relay", outbox.NewWorker(c.OutboxRepo, c.RideProducer, c.Config.OutboxPollInterval).Start)
		launch("offer expiration", c.OfferExpirationWorker.Start)
	}
	ready.Store(true)
	c.Logger.Info("runtime ready", zap.String("role", c.Config.Role), zap.String("probe_addr", c.Config.ProbeAddr))
	failed := false
	select {
	case <-ctx.Done():
	case err := <-failures:
		failed = true
		c.Logger.Error("critical runtime component exited", zap.Error(err))
	}
	ready.Store(false)
	cancel()
	if c.Config.Role == "api" {
		c.OfferRouteSubscriber.Stop()
	}
	shutdownCtx, done := context.WithTimeout(context.Background(), c.Config.ShutdownTimeout)
	defer done()
	if apiServer != nil {
		c.RealtimeHub.CloseAll()
		if err := apiServer.Shutdown(shutdownCtx); err != nil {
			c.Logger.Error("API shutdown failed", zap.Error(err))
			failed = true
		}
	}
	if consumer != nil {
		_ = consumer.Close()
	}
	if err := probeServer.Shutdown(shutdownCtx); err != nil {
		c.Logger.Error("probe shutdown failed", zap.Error(err))
		failed = true
	}
	finished := make(chan struct{})
	go func() { wg.Wait(); close(finished) }()
	select {
	case <-finished:
	case <-shutdownCtx.Done():
		c.Logger.Error("shutdown deadline exceeded")
		failed = true
	}
	if failed {
		return 1
	}
	return 0
}

func kafkaReady(ctx context.Context, brokers string) error {
	first := strings.TrimSpace(strings.Split(brokers, ",")[0])
	conn, err := segmentkafka.DialContext(ctx, "tcp", first)
	if err != nil {
		return err
	}
	defer conn.Close()
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	_, err = conn.ReadPartitions("ride.events")
	return err
}
