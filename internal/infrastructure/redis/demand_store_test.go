package redis

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

func newDemandStoreForTest(t *testing.T) (*RedisDemandStore, context.Context) {
	t.Helper()
	addr := os.Getenv("REDIS_TEST_ADDR")
	if addr == "" {
		t.Skip("REDIS_TEST_ADDR is not set")
	}
	client, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.GetRaw().Close() })
	return NewRedisDemandStore(client, DemandStoreOptions{DemandTTL: time.Hour}), context.Background()
}

func cleanupDemandTestState(t *testing.T, store *RedisDemandStore, ctx context.Context, ids []uuid.UUID, cells ...string) {
	t.Helper()
	for _, id := range ids {
		store.client.GetRaw().Del(ctx, rideDemandKey(id)).Err()
		store.client.GetRaw().SRem(ctx, demandRideRegistryKey, id.String()).Err()
	}
	for _, cell := range cells {
		store.client.GetRaw().Del(ctx, h3CellDemandKey(cell)).Err()
		store.client.GetRaw().SRem(ctx, demandCellRegistryKey, cell).Err()
	}
}

func TestRedisDemandStoreAddRemoveAndReconcile(t *testing.T) {
	store, ctx := newDemandStoreForTest(t)
	cellA, cellB := "test-a-"+uuid.NewString(), "test-b-"+uuid.NewString()
	id := uuid.New()
	t.Cleanup(func() { cleanupDemandTestState(t, store, ctx, []uuid.UUID{id}, cellA, cellB) })
	if _, err := store.ProjectRideDemand(ctx, id, 1, cellA, true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ProjectRideDemand(ctx, id, 2, cellB, true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ProjectRideDemand(ctx, id, 2, cellB, true); err != nil {
		t.Fatal(err)
	}
	if count, err := store.GetCellDemand(ctx, cellA); err != nil || count != 0 {
		t.Fatalf("old cell demand=%d err=%v", count, err)
	}
	if count, err := store.GetCellDemand(ctx, cellB); err != nil || count != 1 {
		t.Fatalf("new cell demand=%d err=%v", count, err)
	}
	if applied, err := store.ProjectRideDemand(ctx, id, 1, cellA, true); err != nil || applied {
		t.Fatalf("stale projection applied=%t err=%v", applied, err)
	}
	if _, err := store.ProjectRideDemand(ctx, id, 3, "", false); err != nil {
		t.Fatal(err)
	}
	if count, err := store.GetCellDemand(ctx, cellB); err != nil || count != 0 {
		t.Fatalf("terminal cell demand=%d err=%v", count, err)
	}
}

func TestRedisDemandStoreConcurrentUpdates(t *testing.T) {
	store, ctx := newDemandStoreForTest(t)
	cell := "test-concurrent-" + uuid.NewString()
	ids := make([]uuid.UUID, 64)
	for i := range ids {
		ids[i] = uuid.New()
	}
	t.Cleanup(func() { cleanupDemandTestState(t, store, ctx, ids, cell) })
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id uuid.UUID) {
			defer wg.Done()
			if _, err := store.ProjectRideDemand(ctx, id, 1, cell, true); err != nil {
				t.Error(err)
			}
		}(id)
	}
	wg.Wait()
	if count, err := store.GetCellDemand(ctx, cell); err != nil || count != len(ids) {
		t.Fatalf("concurrent demand=%d err=%v", count, err)
	}
	for _, id := range ids {
		wg.Add(1)
		go func(id uuid.UUID) {
			defer wg.Done()
			if _, err := store.ProjectRideDemand(ctx, id, 2, "", false); err != nil {
				t.Error(err)
			}
		}(id)
	}
	wg.Wait()
	if count, err := store.GetCellDemand(ctx, cell); err != nil || count != 0 {
		t.Fatalf("terminal demand=%d err=%v", count, err)
	}
}

func TestRedisOccupancyReadsLoadScriptsOnColdCache(t *testing.T) {
	store, ctx := newDemandStoreForTest(t)
	cell := "test-cold-" + uuid.NewString()
	badCell := "test-bad-" + uuid.NewString()
	id, driverID := uuid.New(), uuid.New()
	t.Cleanup(func() {
		cleanupDemandTestState(t, store, ctx, []uuid.UUID{id}, cell, badCell)
		store.client.GetRaw().Del(ctx, h3CellDriversKey(cell), h3CellDriversKey(badCell), h3CellDemandKey(badCell)).Err()
	})
	if err := store.client.GetRaw().SAdd(ctx, h3CellDriversKey(cell), driverID.String()).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.ProjectRideDemand(ctx, id, 1, cell, true); err != nil {
		t.Fatal(err)
	}
	store.client.GetRaw().ScriptFlush(ctx)
	occupancy := NewRedisOccupancyStore(store.client, OccupancyStoreOptions{DemandTTL: time.Hour})
	if got, err := occupancy.GetCellOccupancy(ctx, cell); err != nil || got.SupplyCount != 1 || got.DemandCount != 1 {
		t.Fatalf("occupancy=%+v err=%v", got, err)
	}
	store.client.GetRaw().ScriptFlush(ctx)
	if got, err := store.GetMultiCellDemand(ctx, []string{cell}); err != nil || got[cell] != 1 {
		t.Fatalf("multi demand=%v err=%v", got, err)
	}
	if err := store.client.GetRaw().Set(ctx, h3CellDemandKey(badCell), "wrong type", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetMultiCellDemand(ctx, []string{cell, badCell}); err == nil {
		t.Fatal("wrong type was ignored")
	}
	if err := store.client.GetRaw().Set(ctx, h3CellDriversKey(badCell), "wrong type", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := occupancy.GetMultiCellSupply(ctx, []string{cell, badCell}); err == nil {
		t.Fatal("wrong supply type was ignored")
	}
}
