package config

import (
	"fmt"
	"net"
	"strconv"
)

// Profiling is an explicit private diagnostic option, never part of API routing.
type ProfilingConfig struct {
	Enabled       bool
	Address       string
	MutexFraction int
	BlockRate     int
	MaxSeconds    int
}

func loadProfiling() ProfilingConfig {
	return ProfilingConfig{Enabled: getBool("PROFILING_ENABLED", false), Address: getString("PROFILING_ADDR", "127.0.0.1:6060"), MutexFraction: getInt("PROFILING_MUTEX_FRACTION", 0), BlockRate: getInt("PROFILING_BLOCK_RATE", 0), MaxSeconds: getInt("PROFILING_MAX_SECONDS", 15)}
}

func (c ProfilingConfig) Validate() error {
	if !c.Enabled {
		return nil
	}
	host, port, err := net.SplitHostPort(c.Address)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		return fmt.Errorf("profiling requires a literal loopback listen address")
	}
	p, err := strconv.Atoi(port)
	if err != nil || p < 1 || p > 65535 {
		return fmt.Errorf("invalid profiling port")
	}
	if c.MaxSeconds < 1 || c.MaxSeconds > 30 || c.MutexFraction < 0 || c.MutexFraction > 1000000 || c.BlockRate < 0 || c.BlockRate > 1000000000 {
		return fmt.Errorf("invalid profiling sampling or duration limits")
	}
	return nil
}
