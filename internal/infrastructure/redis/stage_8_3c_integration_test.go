//go:build integration

package redis

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

func stage83CClient(t *testing.T) *Client {
	t.Helper()
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Fatal("REDIS_TEST_ADDR is required")
	}
	client, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.GetRaw().Close() })
	return client
}

func TestStage83CVersionedDemandRaces(t *testing.T) {
	ctx := context.Background()
	clientA := stage83CClient(t)
	clientB := stage83CClient(t)
	a := NewRedisDemandStore(clientA, DemandStoreOptions{DemandTTL: time.Minute})
	b := NewRedisDemandStore(clientB, DemandStoreOptions{DemandTTL: time.Minute})
	id := uuid.New()
	cellA := "stage83c-a-" + uuid.NewString()
	cellB := "stage83c-b-" + uuid.NewString()
	t.Cleanup(func() {
		clientA.GetRaw().Del(ctx, rideDemandKey(id), h3CellDemandKey(cellA), h3CellDemandKey(cellB)).Err()
		clientA.GetRaw().SRem(ctx, demandRideRegistryKey, id.String()).Err()
		clientA.GetRaw().SRem(ctx, demandCellRegistryKey, cellA, cellB).Err()
	})
	if _, err := a.ProjectRideDemand(ctx, id, 1, cellA, true); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	wg.Add(2)
	errs := make(chan error, 2)
	go func() { defer wg.Done(); _, err := a.ProjectRideDemand(ctx, id, 2, cellB, true); errs <- err }()
	go func() { defer wg.Done(); _, err := b.ProjectRideDemand(ctx, id, 1, cellA, true); errs <- err }()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := clientA.GetRaw().ZCard(ctx, h3CellDemandKey(cellA)).Val(); got != 0 {
		t.Fatalf("old cell demand = %d", got)
	}
	if got := clientA.GetRaw().ZCard(ctx, h3CellDemandKey(cellB)).Val(); got != 1 {
		t.Fatalf("new cell demand = %d", got)
	}
	if _, err := b.ProjectRideDemand(ctx, id, 3, "", false); err != nil {
		t.Fatal(err)
	}
	if applied, err := a.ProjectRideDemand(ctx, id, 2, cellB, true); err != nil || applied {
		t.Fatalf("stale active projection applied=%t err=%v", applied, err)
	}
	if got := clientA.GetRaw().ZCard(ctx, h3CellDemandKey(cellB)).Val(); got != 0 {
		t.Fatalf("terminal demand = %d", got)
	}
	if clientA.GetRaw().SIsMember(ctx, demandRideRegistryKey, id.String()).Val() {
		t.Fatal("terminal ride remains active")
	}
	if _, err := b.ProjectRideDemand(ctx, id, 3, "", false); err != nil {
		t.Fatal(err)
	}
}

func TestStage83CSpatialRepairFencesSessionAndSequence(t *testing.T) {
	ctx := context.Background()
	clientA := stage83CClient(t)
	clientB := stage83CClient(t)
	a := NewDriverCache(clientA, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	b := NewDriverCache(clientB, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	id := uuid.New()
	cellA := "stage83c-a-" + uuid.NewString()
	cellB := "stage83c-b-" + uuid.NewString()
	t.Cleanup(func() {
		clientA.GetRaw().Del(ctx, "driver:"+id.String(), driverLocationSessionKey(id),
			"driver:heartbeat:"+id.String(), driverH3CellKey(id), h3CellDriversKey(cellA), h3CellDriversKey(cellB)).Err()
		clientA.GetRaw().ZRem(ctx, driverGeoKey, id.String()).Err()
		clientA.GetRaw().SRem(ctx, "drivers:online", id.String()).Err()
	})
	sessionA := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	registry := NewDriverSessionRegistry(clientA, time.Minute)
	if err := registry.RegisterLocation(ctx, id, sessionA); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := a.ApplyLocation(ctx, id, sessionA, 1, 9.9, 76.2, 5, 0, 0, cellA, 90); err != nil {
		t.Fatal(err)
	}
	snapshot, ok, err := a.ReadAcceptedLocation(ctx, id)
	if err != nil || !ok {
		t.Fatalf("snapshot ok=%t err=%v", ok, err)
	}
	clientA.GetRaw().SRem(ctx, h3CellDriversKey(cellA), id.String())
	clientA.GetRaw().ZRem(ctx, driverGeoKey, id.String())
	if repaired, err := b.RepairAcceptedLocation(ctx, id, snapshot, cellA); err != nil || !repaired {
		t.Fatalf("repair=%t err=%v", repaired, err)
	}
	if !clientA.GetRaw().SIsMember(ctx, h3CellDriversKey(cellA), id.String()).Val() {
		t.Fatal("H3 membership not repaired")
	}
	if clientA.GetRaw().ZScore(ctx, driverGeoKey, id.String()).Err() != nil {
		t.Fatal("GEO membership not repaired")
	}
	if _, err := b.ApplyLocation(ctx, id, sessionA, 2, 10.1, 76.3, 5, 0, 0, cellB, 90); err != nil {
		t.Fatal(err)
	}
	if repaired, err := a.RepairAcceptedLocation(ctx, id, snapshot, cellA); err != nil || repaired {
		t.Fatalf("old sequence repair=%t err=%v", repaired, err)
	}
	if clientA.GetRaw().SIsMember(ctx, h3CellDriversKey(cellA), id.String()).Val() {
		t.Fatal("old cell restored")
	}
	sessionB := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	if err := registry.RegisterLocation(ctx, id, sessionB); err != nil {
		t.Fatal(err)
	}
	index := NewH3DriverIndex(clientA, H3DriverIndexOptions{DriverCellTTL: 90 * time.Second})
	if ids, err := index.GetDriversInCells(ctx, []string{cellB}, 10); err != nil || len(ids) != 0 {
		t.Fatalf("obsolete-session H3 discovery=%v err=%v", ids, err)
	}
	geo := NewGeoService(clientA, 90*time.Second)
	if ids, err := geo.FindNearbyDriversWithDistance(ctx, 10.1, 76.3, 2, 10); err != nil || len(ids) != 0 {
		t.Fatalf("obsolete-session GEO discovery=%v err=%v", ids, err)
	}
	latest, _, err := b.ReadAcceptedLocation(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if repaired, err := a.RepairAcceptedLocation(ctx, id, latest, cellB); err != nil || repaired {
		t.Fatalf("obsolete session repair=%t err=%v", repaired, err)
	}
	if status, err := b.ApplyLocation(ctx, id, sessionB, 1, 10.1, 76.3, 5, 0, 0, cellB, 90); err != nil || status != LocationAccepted {
		t.Fatalf("fresh session update=%v err=%v", status, err)
	}
	if ids, err := index.GetDriversInCells(ctx, []string{cellB}, 10); err != nil || len(ids) != 1 {
		t.Fatalf("new-session H3 discovery=%v err=%v", ids, err)
	}
	if _, err := b.ApplyStatus(ctx, id, "BUSY", 2); err != nil {
		t.Fatal(err)
	}
	if repaired, err := a.RepairAcceptedLocation(ctx, id, latest, cellB); err != nil || repaired {
		t.Fatalf("busy repair=%t err=%v", repaired, err)
	}
}

func TestStage83COrphanSpatialSweep(t *testing.T) {
	ctx := context.Background()
	client := stage83CClient(t)
	cache := NewDriverCache(client, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	id := uuid.New()
	cell := "stage83c-orphan-" + uuid.NewString()
	client.GetRaw().SAdd(ctx, h3CellDriversKey(cell), id.String())
	client.GetRaw().GeoAdd(ctx, driverGeoKey, &goredis.GeoLocation{Name: id.String(), Longitude: 76, Latitude: 10})
	t.Cleanup(func() {
		client.GetRaw().Del(ctx, h3CellDriversKey(cell)).Err()
		client.GetRaw().ZRem(ctx, driverGeoKey, id.String()).Err()
	})
	for range 20 {
		if _, err := cache.SweepSpatialPage(ctx, 100); err != nil {
			t.Fatal(err)
		}
		if !client.GetRaw().SIsMember(ctx, h3CellDriversKey(cell), id.String()).Val() && client.GetRaw().ZScore(ctx, driverGeoKey, id.String()).Err() != nil {
			return
		}
	}
	t.Fatal("orphan H3/GEO member was not pruned")
}
