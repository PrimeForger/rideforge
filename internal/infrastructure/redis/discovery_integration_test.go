package redis

import (
	"context"
	"errors"
	"math"
	"os"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
	"github.com/google/uuid"
)

func discoveryClient(t *testing.T) *Client {
	t.Helper()
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("RIDEFORGE_TEST_REDIS_ADDR required")
		}
		t.Skip("Redis not configured")
	}
	c, err := NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.GetRaw().Close() })
	return c
}
func acceptedDiscoveryDriver(t *testing.T, c *Client, lat, lng float64, cell string) (uuid.UUID, DriverSession) {
	t.Helper()
	ctx := context.Background()
	id := uuid.New()
	s := DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	reg := NewDriverSessionRegistry(c, time.Minute)
	if err := reg.RegisterLocation(ctx, id, s); err != nil {
		t.Fatal(err)
	}
	cache := NewDriverCache(c, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	if _, err := cache.ApplyStatus(ctx, id, "ONLINE", 1); err != nil {
		t.Fatal(err)
	}
	if status, err := cache.ApplyLocation(ctx, id, s, 1, lat, lng, 0, 0, 0, cell, 60); err != nil || status != LocationAccepted {
		t.Fatalf("location=%v %v", status, err)
	}
	t.Cleanup(func() {
		c.GetRaw().SRem(ctx, "drivers:online", id.String())
		c.GetRaw().Del(ctx, "driver:"+id.String(), "driver:heartbeat:"+id.String(), driverLocationSessionKey(id), driverH3CellKey(id))
		c.GetRaw().ZRem(ctx, driverGeoKey, id.String())
		c.GetRaw().SRem(ctx, h3CellDriversKey(cell), id.String())
	})
	return id, s
}
func TestBoundedDiscoveryRefinesAcceptedLocationsAndStalePopulations(t *testing.T) {
	c := discoveryClient(t)
	ctx := context.Background()
	cell := "test-discovery-" + uuid.NewString()
	t.Cleanup(func() { c.GetRaw().Del(ctx, h3CellDriversKey(cell)) })
	inside, _ := acceptedDiscoveryDriver(t, c, 40.1, 50.2, cell)
	outside, _ := acceptedDiscoveryDriver(t, c, 40.2, 50.2, cell)
	stale, _ := acceptedDiscoveryDriver(t, c, 40.1, 50.2, cell)
	obsolete, _ := acceptedDiscoveryDriver(t, c, 40.1, 50.2, cell)
	busy, _ := acceptedDiscoveryDriver(t, c, 40.1, 50.2, cell)
	if err := c.GetRaw().HSet(ctx, "driver:"+stale.String(), "location_updated_at", time.Now().Add(-time.Hour).Unix()).Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.GetRaw().Set(ctx, driverLocationSessionKey(obsolete), "replaced", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err := c.GetRaw().HSet(ctx, "driver:"+busy.String(), "status", "BUSY").Err(); err != nil {
		t.Fatal(err)
	}
	g := NewGeoService(c, time.Minute)
	got, err := g.NearestDrivers(ctx, 40.1, 50.2, 5, []uuid.UUID{outside, stale, obsolete, busy, inside, inside})
	if err != nil || len(got) != 1 || got[0] != inside {
		t.Fatalf("bounded refinement=%v err=%v", got, err)
	}
	// The sole valid driver is buried in 10,000 stale raw members. One sample
	// must terminate at its raw bound regardless of the accepted output count.
	members := make([]any, 10000)
	for i := range members {
		members[i] = uuid.NewString()
	}
	if err := c.GetRaw().SAdd(ctx, h3CellDriversKey(cell), members...).Err(); err != nil {
		t.Fatal(err)
	}
	index := NewH3DriverIndex(c, H3DriverIndexOptions{DriverCellTTL: time.Minute})
	raw, err := index.CellMembers(ctx, cell, 17)
	if err != nil || len(raw) != 17 {
		t.Fatalf("sample=%d %v", len(raw), err)
	}
	if _, err := index.GetDriversInCells(ctx, []string{cell}, 17); err != nil {
		t.Fatal(err)
	}
	// Candidate-only refinement remains bounded even with unrelated GEO rows.
	prefix, err := g.NearbyDriverIDs(ctx, 40.1, 50.2, 5, 2)
	if err != nil || len(prefix) != 2 {
		t.Fatalf("prefix=%d %v", len(prefix), err)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := g.NearbyDriverIDs(cancelled, 40.1, 50.2, 5, 2); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel=%v", err)
	}
	if _, err := index.CellMembers(ctx, cell, 0); err == nil {
		t.Fatal("unbounded cell lookup accepted")
	}
	// Wrong-type execution failure must propagate, never become empty supply.
	bad := "test-discovery-" + uuid.NewString()
	defer c.GetRaw().Del(ctx, h3CellDriversKey(bad))
	if err := c.GetRaw().Set(ctx, h3CellDriversKey(bad), "wrong-type", 0).Err(); err != nil {
		t.Fatal(err)
	}
	if _, err := index.CellMembers(ctx, bad, 2); err == nil {
		t.Fatal("Redis execution failure suppressed")
	}
	closed := discoveryClient(t)
	_ = closed.GetRaw().Close()
	if _, err := NewGeoService(closed).NearbyDriverIDs(ctx, 40.1, 50.2, 5, 2); err == nil {
		t.Fatal("closed Redis dependency became empty supply")
	}
}
func TestDiscoveryMovementUsesNewAcceptedPosition(t *testing.T) {
	c := discoveryClient(t)
	ctx := context.Background()
	cellA := "test-a-" + uuid.NewString()
	cellB := "test-b-" + uuid.NewString()
	defer c.GetRaw().Del(ctx, h3CellDriversKey(cellA), h3CellDriversKey(cellB))
	id, s := acceptedDiscoveryDriver(t, c, 40.1, 50.2, cellA)
	g := NewGeoService(c, time.Minute)
	cache := NewDriverCache(c, DriverCacheOptions{HeartbeatTTL: time.Minute, SessionTTL: time.Minute})
	// Capture membership, then deterministically commit a newer accepted move.
	index := NewH3DriverIndex(c, H3DriverIndexOptions{DriverCellTTL: time.Minute})
	raw, err := index.CellMembers(ctx, cellA, 10)
	if err != nil || len(raw) != 1 {
		t.Fatal(raw, err)
	}
	moved := make(chan struct{})
	errs := make(chan error, 1)
	go func() {
		_, err := cache.ApplyLocation(ctx, id, s, 2, 40.2, 50.2, 0, 0, 0, cellB, 60)
		errs <- err
		close(moved)
	}()
	<-moved
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	got, err := g.NearestDrivers(ctx, 40.1, 50.2, 5, []uuid.UUID{id})
	if err != nil || len(got) != 0 {
		t.Fatalf("old position authorized discovery %v %v", got, err)
	}
	// An independent client sees the new position and old-session GPS is fenced.
	other := discoveryClient(t)
	got, err = NewGeoService(other, time.Minute).NearestDrivers(ctx, 40.2, 50.2, 5, []uuid.UUID{id})
	if err != nil || len(got) != 1 {
		t.Fatal(got, err)
	}
	if err := c.GetRaw().Set(ctx, driverLocationSessionKey(id), "replacement", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	got, err = g.NearestDrivers(ctx, 40.2, 50.2, 5, []uuid.UUID{id})
	if err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestDiscoveryDensityProbeRespectsCellLimit(t *testing.T) {
	c := discoveryClient(t)
	h := geo.NewH3Service(8, 1)
	center, err := h.CenterCell(40.1, 50.2)
	if err != nil {
		t.Fatal(err)
	}
	_, cells, err := NewH3DensityProvider(c, h).DriverCountInRing(context.Background(), center, 1, 2)
	if err != nil || cells != 2 {
		t.Fatalf("density cells=%d err=%v", cells, err)
	}
}

func TestDiscoveryRadiusBoundaryAcrossLatitudes(t *testing.T) {
	c := discoveryClient(t)
	g := NewGeoService(c, time.Minute)
	for _, origin := range [][2]float64{{0, 179.99}, {60, -179.99}, {-60, 21.25}} {
		cell := "boundary-" + uuid.NewString()
		t.Cleanup(func() { c.GetRaw().Del(context.Background(), h3CellDriversKey(cell)) })
		delta := 5 / 6372.797560856 * 180 / math.Pi
		inside, _ := acceptedDiscoveryDriver(t, c, origin[0]+delta*(1-1e-6), origin[1], cell)
		outside, _ := acceptedDiscoveryDriver(t, c, origin[0]+delta*(1+1e-6), origin[1], cell)
		got, err := g.NearestDrivers(context.Background(), origin[0], origin[1], 5, []uuid.UUID{outside, inside})
		if err != nil || len(got) != 1 || got[0] != inside {
			t.Fatalf("radius at latitude %f: ids=%v err=%v", origin[0], got, err)
		}
	}
}
