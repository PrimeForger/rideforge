package observability

import (
	"database/sql"

	"github.com/prometheus/client_golang/prometheus"
)

// RegisterDatabasePool exposes live database/sql pool state without a polling goroutine.
func RegisterDatabasePool(reg prometheus.Registerer, db *sql.DB) {
	if reg == nil || db == nil {
		return
	}
	for _, metric := range []struct {
		name string
		help string
		read func(sql.DBStats) float64
	}{
		{"postgres_pool_open_connections", "Open PostgreSQL pool connections", func(s sql.DBStats) float64 { return float64(s.OpenConnections) }},
		{"postgres_pool_in_use_connections", "In-use PostgreSQL pool connections", func(s sql.DBStats) float64 { return float64(s.InUse) }},
		{"postgres_pool_idle_connections", "Idle PostgreSQL pool connections", func(s sql.DBStats) float64 { return float64(s.Idle) }},
		{"postgres_pool_wait_count", "Cumulative PostgreSQL pool waits", func(s sql.DBStats) float64 { return float64(s.WaitCount) }},
		{"postgres_pool_wait_duration_seconds", "Cumulative PostgreSQL pool wait duration", func(s sql.DBStats) float64 { return s.WaitDuration.Seconds() }},
		{"postgres_pool_max_open_connections", "Configured PostgreSQL pool open-connection cap", func(s sql.DBStats) float64 { return float64(s.MaxOpenConnections) }},
	} {
		m := metric
		_ = reg.Register(prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: m.name, Help: m.help}, func() float64 {
			return m.read(db.Stats())
		}))
	}
}
