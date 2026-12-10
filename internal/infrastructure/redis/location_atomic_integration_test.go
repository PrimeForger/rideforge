//go:build integration

package redis

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

func TestAtomicLocationOrderingAndEligibility(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Fatal("REDIS_TEST_ADDR is required")
	}
	clientA, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer clientA.GetRaw().Close()
	clientB, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer clientB.GetRaw().Close()
	ctx := context.Background()
	id := uuid.New()
	session := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	registry := NewDriverSessionRegistry(clientA, time.Minute)
	if err := registry.RegisterLocation(ctx, id, session); err != nil {
		t.Fatal(err)
	}
	cacheA := NewDriverCache(clientA, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	cacheB := NewDriverCache(clientB, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	if _, err := cacheA.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		seq      int64
		lat, lng float64
		cell     string
		want     LocationUpdateStatus
	}{
		{100, 9.9, 76.2, "cell-a", LocationAccepted},
		{101, 10.1, 76.3, "cell-b", LocationAccepted},
		{100, 11, 77, "cell-a", LocationStale},
		{101, 11, 77, "cell-a", LocationDuplicate},
	} {
		got, err := cacheB.ApplyLocation(ctx, id, session, tc.seq, tc.lat, tc.lng, 5, 0, 0, tc.cell, 90)
		if err != nil {
			t.Fatal(err)
		}
		if got != tc.want {
			t.Fatalf("seq %d: got %v, want %v", tc.seq, got, tc.want)
		}
	}
	position, err := clientA.GetRaw().GeoPos(ctx, driverGeoKey, id.String()).Result()
	if err != nil {
		t.Fatal(err)
	}
	if len(position) != 1 || position[0] == nil || position[0].Latitude < 10 || position[0].Latitude > 10.2 {
		t.Fatalf("wrong GEO position: %#v", position)
	}
	cell, err := clientA.GetRaw().Get(ctx, driverH3CellKey(id)).Result()
	if err != nil || cell != "cell-b" {
		t.Fatalf("wrong H3 mapping: %q, %v", cell, err)
	}
	if n := clientA.GetRaw().SIsMember(ctx, h3CellDriversKey("cell-a"), id.String()).Val(); n {
		t.Fatal("old cell still contains driver")
	}
	if _, err := cacheA.ApplyStatus(ctx, id, "BUSY", 2); err != nil {
		t.Fatal(err)
	}
	got, err := cacheB.ApplyLocation(ctx, id, session, 102, 12, 78, 5, 0, 0, "cell-c", 90)
	if err != nil || got != LocationAccepted {
		t.Fatalf("busy update = %v, %v", got, err)
	}
	if n := clientA.GetRaw().SIsMember(ctx, h3CellDriversKey("cell-c"), id.String()).Val(); n {
		t.Fatal("busy driver indexed")
	}
	if clientA.GetRaw().ZScore(ctx, driverGeoKey, id.String()).Err() != goredis.Nil || clientA.GetRaw().SIsMember(ctx, "drivers:online", id.String()).Val() {
		t.Fatal("busy tracking restored available supply")
	}
	if seq := clientA.GetRaw().HGet(ctx, "driver:"+id.String(), "location_seq").Val(); seq != "102" {
		t.Fatal("busy tracking did not retain sequence")
	}
	if applied, err := cacheA.ApplyStatus(ctx, id, "ONLINE", 1); err != nil || applied {
		t.Fatalf("stale ONLINE projection applied=%t err=%v", applied, err)
	}
	if got, err := clientA.GetRaw().HGet(ctx, "driver:"+id.String(), "status").Result(); err != nil || got != "BUSY" {
		t.Fatalf("status after stale projection=%q err=%v", got, err)
	}
	if _, err := cacheA.ApplyStatus(ctx, id, "ONLINE", 3); err != nil {
		t.Fatal(err)
	}
	if clientA.GetRaw().SIsMember(ctx, "drivers:online", id.String()).Val() || clientA.GetRaw().Exists(ctx, "driver:heartbeat:"+id.String()).Val() != 0 {
		t.Fatal("completion manufactured freshness")
	}
	if got, err := cacheB.ApplyLocation(ctx, id, session, 103, 12, 78, 5, 0, 0, "cell-c", 90); err != nil || got != LocationAccepted {
		t.Fatalf("fresh post-completion GPS %v %v", got, err)
	}
	if !clientA.GetRaw().SIsMember(ctx, "drivers:online", id.String()).Val() {
		t.Fatal("fresh post-completion GPS did not restore supply")
	}
	if _, err := cacheA.ApplyStatus(ctx, id, "OFFLINE", 4); err != nil {
		t.Fatal(err)
	}
	if _, err := clientA.GetRaw().Del(ctx, "driver:"+id.String(), driverLocationSessionKey(id), driverH3CellKey(id), "driver:heartbeat:"+id.String()).Result(); err != nil {
		t.Fatal(err)
	}
}

func TestConcurrentIndependentClientsAndSessionFence(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Fatal("REDIS_TEST_ADDR is required")
	}
	a, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer a.GetRaw().Close()
	b, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer b.GetRaw().Close()
	ctx := context.Background()
	id := uuid.New()
	old := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	registry := NewDriverSessionRegistry(a, time.Minute)
	if err := registry.RegisterLocation(ctx, id, old); err != nil {
		t.Fatal(err)
	}
	ca := NewDriverCache(a, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	cb := NewDriverCache(b, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	if _, err := ca.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	start := make(chan struct{})
	results := make(chan LocationUpdateStatus, 2)
	for _, tc := range []struct {
		cache *DriverCache
		seq   int64
		lat   float64
		cell  string
	}{{ca, 100, 9.9, "cell-a"}, {cb, 101, 10.1, "cell-b"}} {
		wg.Add(1)
		go func(cache *DriverCache, seq int64, lat float64, cell string) {
			defer wg.Done()
			<-start
			got, err := cache.ApplyLocation(ctx, id, old, seq, lat, 76.2, 5, 0, 0, cell, 90)
			if err != nil {
				t.Error(err)
				return
			}
			results <- got
		}(tc.cache, tc.seq, tc.lat, tc.cell)
	}
	close(start)
	wg.Wait()
	close(results)
	for got := range results {
		if got != LocationAccepted && got != LocationStale {
			t.Fatalf("unexpected result %v", got)
		}
	}
	if got := a.GetRaw().HGet(ctx, "driver:"+id.String(), "location_seq").Val(); got != "101" {
		t.Fatalf("final seq=%q", got)
	}
	if got := a.GetRaw().Get(ctx, driverH3CellKey(id)).Val(); got != "cell-b" {
		t.Fatalf("final cell=%q", got)
	}
	newSession := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	if err := registry.RegisterLocation(ctx, id, newSession); err != nil {
		t.Fatal(err)
	}
	if err := registry.Register(ctx, id, old); err != nil {
		t.Fatal(err)
	}
	if routed, err := registry.Lookup(ctx, id); err != nil || routed == nil || *routed != old {
		t.Fatalf("HTTP location session displaced offer route: %#v %v", routed, err)
	}
	if got, err := cb.ApplyLocation(ctx, id, old, 102, 11, 77, 5, 0, 0, "cell-c", 90); err != nil || got != LocationObsoleteSession {
		t.Fatalf("old session=%v, %v", got, err)
	}
	if got, err := cb.ApplyLocation(ctx, id, newSession, 1, 12, 78, 5, 0, 0, "cell-c", 90); err != nil || got != LocationAccepted {
		t.Fatalf("new session reset=%v, %v", got, err)
	}
	if got := a.GetRaw().Get(ctx, driverH3CellKey(id)).Val(); got != "cell-c" {
		t.Fatalf("new cell=%q", got)
	}
	if _, err := a.GetRaw().Del(ctx, "driver:"+id.String(), driverLocationSessionKey(id), driverH3CellKey(id), "driver:heartbeat:"+id.String()).Result(); err != nil {
		t.Fatal(err)
	}
}

func TestRecoveryCannotOverwriteNewerAcceptedLocation(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Fatal("REDIS_TEST_ADDR is required")
	}
	rc, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.GetRaw().Close()
	ctx := context.Background()
	id := uuid.New()
	session := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	registry := NewDriverSessionRegistry(rc, time.Minute)
	if err := registry.RegisterLocation(ctx, id, session); err != nil {
		t.Fatal(err)
	}
	cache := NewDriverCache(rc, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	index := NewH3DriverIndex(rc, H3DriverIndexOptions{DriverCellTTL: time.Minute})
	geo := NewGeoService(rc)
	if _, err := cache.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	if got, err := cache.ApplyLocation(ctx, id, session, 100, 9.9, 76.2, 5, 0, 0, "cell-a", 60); err != nil || got != LocationAccepted {
		t.Fatalf("first=%v %v", got, err)
	}
	if got, err := cache.ApplyLocation(ctx, id, session, 101, 10.1, 76.3, 5, 0, 0, "cell-b", 60); err != nil || got != LocationAccepted {
		t.Fatalf("second=%v %v", got, err)
	}
	if result, err := index.UpdateDriverCell(ctx, id, "cell-a", 9.9, 76.2, 1); err != nil || result.Status != DriverCellSkipped {
		t.Fatalf("stale H3 repair=%+v %v", result, err)
	}
	if restored, err := geo.UpdateDriverLocation(ctx, id, 9.9, 76.2, 1); err != nil || restored {
		t.Fatalf("stale GEO repair=%t %v", restored, err)
	}
	if got := rc.GetRaw().Get(ctx, driverH3CellKey(id)).Val(); got != "cell-b" {
		t.Fatalf("cell=%q", got)
	}
	if _, err := rc.GetRaw().ZRem(ctx, driverGeoKey, id.String()).Result(); err != nil {
		t.Fatal(err)
	}
	if _, err := rc.GetRaw().SRem(ctx, h3CellDriversKey("cell-b"), id.String()).Result(); err != nil {
		t.Fatal(err)
	}
	if result, err := index.UpdateDriverCell(ctx, id, "cell-b", 10.1, 76.3, 1); err != nil || result.Status != DriverCellUnchanged {
		t.Fatalf("fresh H3 repair=%+v %v", result, err)
	}
	if restored, err := geo.UpdateDriverLocation(ctx, id, 10.1, 76.3, 1); err != nil || !restored {
		t.Fatalf("fresh GEO repair=%t %v", restored, err)
	}
	if _, err := cache.ApplyStatus(ctx, id, "BUSY", 2); err != nil {
		t.Fatal(err)
	}
	if result, err := index.UpdateDriverCell(ctx, id, "cell-b", 10.1, 76.3, 1); err != nil || result.Status != DriverCellSkipped {
		t.Fatalf("busy H3 repair=%+v %v", result, err)
	}
	if _, err := rc.GetRaw().Del(ctx, "driver:"+id.String(), driverLocationSessionKey(id), driverH3CellKey(id), "driver:heartbeat:"+id.String()).Result(); err != nil {
		t.Fatal(err)
	}
}

func TestDiscoveryRejectsExpiredLocationFreshness(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Fatal("REDIS_TEST_ADDR is required")
	}
	rc, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer rc.GetRaw().Close()
	ctx := context.Background()
	id := uuid.New()
	session := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	registry := NewDriverSessionRegistry(rc, time.Minute)
	if err := registry.RegisterLocation(ctx, id, session); err != nil {
		t.Fatal(err)
	}
	cache := NewDriverCache(rc, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	index := NewH3DriverIndex(rc, H3DriverIndexOptions{DriverCellTTL: time.Minute})
	geo := NewGeoService(rc, time.Minute)
	if _, err := cache.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	if got, err := cache.ApplyLocation(ctx, id, session, 1, 9.9, 76.2, 5, 0, 0, "cell-fresh", 60); err != nil || got != LocationAccepted {
		t.Fatalf("apply=%v %v", got, err)
	}
	if ids, err := index.GetDriversInCells(ctx, []string{"cell-fresh"}, 10); err != nil || len(ids) != 1 {
		t.Fatalf("fresh H3=%v %v", ids, err)
	}
	if _, err := rc.GetRaw().Del(ctx, "driver:heartbeat:"+id.String()).Result(); err != nil {
		t.Fatal(err)
	}
	if ids, err := index.GetDriversInCells(ctx, []string{"cell-fresh"}, 10); err != nil || len(ids) != 0 {
		t.Fatalf("expired H3=%v %v", ids, err)
	}
	if ids, err := geo.FindNearbyDriversWithDistance(ctx, 9.9, 76.2, 1, 100); err != nil {
		t.Fatal(err)
	} else {
		for _, candidate := range ids {
			if candidate.ID == id {
				t.Fatalf("expired driver remained discoverable through GEO: %v", ids)
			}
		}
	}
	if got, err := cache.ApplyLocation(ctx, id, session, 2, 9.9, 76.2, 5, 0, 0, "cell-fresh", 60); err != nil || got != LocationAccepted {
		t.Fatalf("refresh=%v %v", got, err)
	}
	if ids, err := index.GetDriversInCells(ctx, []string{"cell-fresh"}, 10); err != nil || len(ids) != 1 {
		t.Fatalf("recovered H3=%v %v", ids, err)
	}
	if _, err := rc.GetRaw().Del(ctx, "driver:"+id.String(), driverLocationSessionKey(id), driverH3CellKey(id), "driver:heartbeat:"+id.String()).Result(); err != nil {
		t.Fatal(err)
	}
}

func TestLocationRedisExecutionErrorAndStateLoss(t *testing.T) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Fatal("REDIS_TEST_ADDR is required")
	}
	raw := goredis.NewClient(&goredis.Options{Addr: addr, DB: 15})
	defer raw.Close()
	rc := &Client{rdb: raw}
	ctx := context.Background()
	id := uuid.New()
	old := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	registry := NewDriverSessionRegistry(rc, time.Minute)
	cache := NewDriverCache(rc, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	if err := registry.RegisterLocation(ctx, id, old); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	if err := raw.Set(ctx, driverGeoKey, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if got, err := cache.ApplyLocation(ctx, id, old, 1, 9.9, 76.2, 5, 0, 0, "cell-a", 60); !errors.Is(err, ErrLocationConsistency) || got != 0 {
		t.Fatalf("execution error falsely succeeded: %v %v", got, err)
	}
	if got := raw.HGet(ctx, "driver:"+id.String(), "location_seq").Val(); got != "" {
		t.Fatalf("failed script advanced seq=%q", got)
	}
	if err := raw.Del(ctx, driverGeoKey).Err(); err != nil {
		t.Fatal(err)
	}
	if got, err := cache.ApplyLocation(ctx, id, old, 1, 9.9, 76.2, 5, 0, 0, "cell-a", 60); err != nil || got != LocationAccepted {
		t.Fatalf("retry after fix=%v %v", got, err)
	}
	// Remove this driver's keys to model Redis losing its ephemeral state.
	if _, err := raw.Del(ctx, "driver:"+id.String(), driverLocationSessionKey(id), driverH3CellKey(id), "driver:heartbeat:"+id.String()).Result(); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ZRem(ctx, driverGeoKey, id.String()).Result(); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.SRem(ctx, h3CellDriversKey("cell-a"), id.String()).Result(); err != nil {
		t.Fatal(err)
	}
	if got, err := cache.ApplyLocation(ctx, id, old, 2, 10, 77, 5, 0, 0, "cell-b", 60); err != nil || got != LocationObsoleteSession {
		t.Fatalf("old session after loss=%v %v", got, err)
	}
	newSession := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	if err := registry.RegisterLocation(ctx, id, newSession); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	if got, err := cache.ApplyLocation(ctx, id, newSession, 1, 10, 77, 5, 0, 0, "cell-b", 60); err != nil || got != LocationAccepted {
		t.Fatalf("new session after loss=%v %v", got, err)
	}
	if err := raw.Set(ctx, driverGeoKey, "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if applied, err := cache.ApplyStatus(ctx, id, "BUSY", 2); err == nil || applied {
		t.Fatalf("status projection execution error falsely succeeded: %t %v", applied, err)
	}
	if status := raw.HGet(ctx, "driver:"+id.String(), "status").Val(); status != "ONLINE" {
		t.Fatalf("failed projection partially changed status to %q", status)
	}
	if member := raw.SIsMember(ctx, h3CellDriversKey("cell-b"), id.String()).Val(); !member {
		t.Fatal("failed projection removed H3 membership")
	}
	if err := raw.Del(ctx, driverGeoKey).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Del(ctx, "driver:"+id.String(), driverLocationSessionKey(id), driverH3CellKey(id), "driver:heartbeat:"+id.String()).Result(); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.ZRem(ctx, driverGeoKey, id.String()).Result(); err != nil {
		t.Fatal(err)
	}
	if _, err := raw.SRem(ctx, h3CellDriversKey("cell-b"), id.String()).Result(); err != nil {
		t.Fatal(err)
	}
	unavailableRaw := goredis.NewClient(&goredis.Options{Addr: "127.0.0.1:1", DialTimeout: 100 * time.Millisecond, MaxRetries: 0})
	defer unavailableRaw.Close()
	unavailableCache := NewDriverCache(&Client{rdb: unavailableRaw}, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	if got, err := unavailableCache.ApplyLocation(ctx, id, newSession, 2, 11, 78, 5, 0, 0, "cell-c", 60); !errors.Is(err, ErrLocationStorageUnavailable) || got != 0 {
		t.Fatalf("Redis outage falsely succeeded: %v %v", got, err)
	}
}

func BenchmarkAtomicLocationUpdate(b *testing.B) {
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		b.Fatal("REDIS_TEST_ADDR is required")
	}
	client, err := NewClient(addr)
	if err != nil {
		b.Fatal(err)
	}
	defer client.GetRaw().Close()
	ctx := context.Background()
	id := uuid.New()
	session := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	registry := NewDriverSessionRegistry(client, time.Minute)
	cache := NewDriverCache(client, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	if err := registry.RegisterLocation(ctx, id, session); err != nil {
		b.Fatal(err)
	}
	if _, err := cache.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() {
		_, _ = cache.ApplyStatus(ctx, id, "OFFLINE", 2)
		_, _ = client.GetRaw().Del(ctx, "driver:"+id.String(), driverLocationSessionKey(id)).Result()
	})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		status, err := cache.ApplyLocation(ctx, id, session, int64(i+1), 9.9, 76.2, 5, 0, 0, "bench-cell", 60)
		if err != nil || status != LocationAccepted {
			b.Fatalf("update %d: status=%v error=%v", i, status, err)
		}
	}
}

func TestLocationAfterActualRedisRestart(t *testing.T) {
	container := os.Getenv("RIDEFORGE_TEST_REDIS_RESTART_CONTAINER")
	if container == "" {
		t.Skip("set RIDEFORGE_TEST_REDIS_RESTART_CONTAINER to restart an isolated disposable Redis container")
	}
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Fatal("REDIS_TEST_ADDR is required")
	}
	client, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer client.GetRaw().Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	id := uuid.New()
	old := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	registry := NewDriverSessionRegistry(client, time.Minute)
	cache := NewDriverCache(client, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	if err := registry.RegisterLocation(ctx, id, old); err != nil {
		t.Fatal(err)
	}
	if _, err := cache.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	if got, err := cache.ApplyLocation(ctx, id, old, 100, 9.9, 76.2, 5, 0, 0, "before-restart", 60); err != nil || got != LocationAccepted {
		t.Fatalf("before restart=%v %v", got, err)
	}
	if output, err := exec.CommandContext(ctx, "docker", "restart", container).CombinedOutput(); err != nil {
		t.Fatalf("restart disposable Redis: %v: %s", err, output)
	}
	for deadline := time.Now().Add(5 * time.Second); client.GetRaw().Ping(ctx).Err() != nil; {
		if time.Now().After(deadline) {
			t.Fatal("Redis did not become ready after restart")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// Model loss of this driver's ephemeral projection, regardless of whether
	// the test container restores an RDB snapshot on restart.
	if err := client.GetRaw().Del(ctx, "driver:"+id.String(), driverLocationSessionKey(id), driverH3CellKey(id), "driver:heartbeat:"+id.String()).Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.GetRaw().ZRem(ctx, driverGeoKey, id.String()).Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.GetRaw().SRem(ctx, h3CellDriversKey("before-restart"), id.String()).Err(); err != nil {
		t.Fatal(err)
	}
	if got, err := cache.ApplyLocation(ctx, id, old, 101, 10, 77, 5, 0, 0, "after-restart", 60); err != nil || got != LocationObsoleteSession {
		t.Fatalf("old session after restart=%v %v", got, err)
	}
	next := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	if err := registry.RegisterLocation(ctx, id, next); err != nil {
		t.Fatal(err)
	}
	if got, err := cache.ApplyLocation(ctx, id, next, 1, 10, 77, 5, 0, 0, "after-restart", 60); err != nil || got != LocationIneligible {
		t.Fatalf("missing status projection after restart=%v %v", got, err)
	}
	if _, err := cache.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	if got, err := cache.ApplyLocation(ctx, id, next, 1, 10, 77, 5, 0, 0, "after-restart", 60); err != nil || got != LocationAccepted {
		t.Fatalf("authorized update after restart=%v %v", got, err)
	}
	if got := client.GetRaw().HGet(ctx, "driver:"+id.String(), "location_seq").Val(); got != "1" {
		t.Fatalf("restored sequence=%q", got)
	}
	_, _ = cache.ApplyStatus(ctx, id, "OFFLINE", 2)
	_, _ = client.GetRaw().Del(ctx, "driver:"+id.String(), driverLocationSessionKey(id)).Result()
}
