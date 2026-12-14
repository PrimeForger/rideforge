//go:build integration

package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestStage9WorkloadMemoryGuard(t *testing.T) {
	file := filepath.Join(t.TempDir(), "memory.json")
	t.Setenv("STAGE9_HOST_MEMORY_FILE", file)
	for _, tc := range []struct {
		name      string
		available uint64
		age       time.Duration
		want      bool
	}{
		{"reserve met", 2 << 30, 0, true}, {"reserve breached", (1 << 30) - 1, 0, false}, {"stale", 2 << 30, 20 * time.Second, false}, {"future evidence", 2 << 30, -time.Minute, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data, _ := json.Marshal(map[string]any{"memory_available_bytes": tc.available, "sampled_unix": time.Now().Add(-tc.age).Unix(), "host_disk_free_bytes": 6 << 30, "resource_evidence_valid": true})
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			if (stage9MemoryGuard() == nil) != tc.want {
				t.Fatal("incorrect guard outcome")
			}
		})
	}
	for _, field := range []string{"host_disk_free_bytes", "resource_evidence_valid", "container_oom_killed", "sustained_swap_pressure"} {
		t.Run(field, func(t *testing.T) {
			fields := map[string]any{"memory_available_bytes": 2 << 30, "sampled_unix": time.Now().Unix(), "host_disk_free_bytes": 6 << 30, "resource_evidence_valid": true}
			switch field {
			case "host_disk_free_bytes":
				fields[field] = (5 << 30) - 1
			case "resource_evidence_valid":
				fields[field] = false
			default:
				fields[field] = true
			}
			data, _ := json.Marshal(fields)
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			if stage9MemoryGuard() == nil {
				t.Fatal("resource failure allowed workload")
			}
		})
	}
	if err := os.WriteFile(file, []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	if stage9MemoryGuard() == nil {
		t.Fatal("corrupt memory evidence allowed workload")
	}
}

func TestStage9WorkloadGuardCancelsBlockedWork(t *testing.T) {
	file := filepath.Join(t.TempDir(), "resources.json")
	t.Setenv("STAGE9_HOST_MEMORY_FILE", file)
	data, _ := json.Marshal(map[string]any{"memory_available_bytes": 2 << 30, "sampled_unix": time.Now().Unix(), "host_disk_free_bytes": 1 << 30, "resource_evidence_valid": true})
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	failures := make(chan error, 1)
	done := stage9GuardWork(ctx, cancel, func(err error) { failures <- err })
	select {
	case <-ctx.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("resource failure did not cancel blocked work")
	}
	<-done
	select {
	case err := <-failures:
		if err == nil {
			t.Fatal("missing failure")
		}
	default:
		t.Fatal("missing guard failure")
	}
}
