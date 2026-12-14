package observability

import (
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"time"
)

var identityOperations = promauto.NewCounterVec(prometheus.CounterOpts{Name: "rideforge_identity_operations_total", Help: "Identity verification, cache and resolution outcomes."}, []string{"stage", "outcome"})
var identityLatency = promauto.NewHistogramVec(prometheus.HistogramOpts{Name: "rideforge_identity_operation_seconds", Help: "Identity operation latency.", Buckets: prometheus.DefBuckets}, []string{"stage"})
var IdentitySessionEvents = promauto.NewCounterVec(prometheus.CounterOpts{Name: "rideforge_identity_session_events_total", Help: "Bounded session expiry/revocation audit outcomes."}, []string{"reason", "outcome"})

type IdentityTelemetry struct{}

func RecordAuthorizationDenial() {
	identityOperations.WithLabelValues("resource_authorization", "denied").Inc()
}

func (IdentityTelemetry) ObserveIdentity(stage, outcome string, elapsed time.Duration) {
	identityOperations.WithLabelValues(stage, outcome).Inc()
	identityLatency.WithLabelValues(stage).Observe(elapsed.Seconds())
}
