package demand

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type demandRecoveryRideRepositoryFake struct {
	rides []*ride.Ride
}

func (f *demandRecoveryRideRepositoryFake) Save(context.Context, *ride.Ride) error { return nil }
func (f *demandRecoveryRideRepositoryFake) InsertTx(context.Context, *sql.Tx, *ride.Ride) error {
	return nil
}
func (f *demandRecoveryRideRepositoryFake) InsertWithGeographyTx(context.Context, *sql.Tx, *ride.Ride, ports.RideGeography) error {
	return nil
}
func (f *demandRecoveryRideRepositoryFake) SaveTx(context.Context, *sql.Tx, *ride.Ride) error {
	return nil
}
func (f *demandRecoveryRideRepositoryFake) GetByID(_ context.Context, id uuid.UUID) (*ride.Ride, error) {
	for _, r := range f.rides {
		if r.ID == id {
			return r, nil
		}
	}
	return nil, sql.ErrNoRows
}
func (f *demandRecoveryRideRepositoryFake) GetByIDTx(context.Context, *sql.Tx, uuid.UUID) (*ride.Ride, error) {
	return nil, nil
}
func (f *demandRecoveryRideRepositoryFake) GetByIDForUpdateTx(context.Context, *sql.Tx, uuid.UUID) (*ride.Ride, error) {
	return nil, nil
}
func (f *demandRecoveryRideRepositoryFake) GetActiveRides(context.Context) ([]*ride.Ride, error) {
	return f.rides, nil
}
func (f *demandRecoveryRideRepositoryFake) ListActiveRidePage(_ context.Context, after uuid.UUID, limit int) ([]*ride.Ride, error) {
	var result []*ride.Ride
	for _, r := range f.rides {
		if (r.Status == ride.StatusRequested || r.Status == ride.StatusMatching) && r.ID.String() > after.String() {
			result = append(result, r)
		}
	}
	if len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

func TestDemandRecoveryReconcilesExpectedAndRedisOnlyCells(t *testing.T) {
	h3 := geo.NewH3Service(8, 1)
	lat, lng := 9.9312, 76.2673
	activeCell, err := h3.CellForLocation(lat, lng)
	if err != nil {
		t.Fatal(err)
	}
	wrongCell, err := h3.CellForLocation(0, 0)
	if err != nil {
		t.Fatal(err)
	}
	staleCell, err := h3.CellForLocation(40.7128, -74.0060)
	if err != nil {
		t.Fatal(err)
	}
	activeID := uuid.New()
	terminalID := uuid.New()
	activeRide := &ride.Ride{
		ID: activeID, Status: ride.StatusMatching,
		PickupLatitude: lat, PickupLongitude: lng, CreatedAt: time.Now(),
	}
	terminalRide := &ride.Ride{
		ID: terminalID, Status: ride.StatusCancelled,
		PickupLatitude: lat, PickupLongitude: lng, CreatedAt: time.Now(),
	}
	store := newMockDemandStore()
	store.added[wrongCell] = map[uuid.UUID]struct{}{activeID: {}}
	store.added[staleCell] = map[uuid.UUID]struct{}{terminalID: {}}
	service := NewDemandRecoveryService(
		&demandRecoveryRideRepositoryFake{rides: []*ride.Ride{activeRide, terminalRide}},
		h3,
		store,
		nil,
	)

	result, err := service.RebuildDemand(context.Background())
	if err != nil {
		t.Fatalf("RebuildDemand() error = %v", err)
	}
	if result.TotalActiveRides != 1 {
		t.Fatalf("TotalActiveRides = %d, want 1", result.TotalActiveRides)
	}
	if _, ok := store.added[activeCell][activeID]; !ok {
		t.Fatalf("active ride was not projected into derived cell %s", activeCell)
	}
	if len(store.added[wrongCell]) != 0 {
		t.Fatalf("wrong cell %s should be empty, got %d rides", wrongCell, len(store.added[wrongCell]))
	}
	if len(store.added[staleCell]) != 0 {
		t.Fatalf("stale-only cell %s should be empty, got %d rides", staleCell, len(store.added[staleCell]))
	}
	if _, ok := store.added[activeCell][terminalID]; ok {
		t.Fatal("terminal ride was included in demand reconciliation")
	}
}

func TestDemandRecoveryPagesAndResumes(t *testing.T) {
	a := uuid.MustParse("10000000-0000-4000-8000-000000000001")
	b := uuid.MustParse("20000000-0000-4000-8000-000000000002")
	repo := &demandRecoveryRideRepositoryFake{rides: []*ride.Ride{
		{ID: a, Status: ride.StatusRequested, PickupLatitude: 9.9, PickupLongitude: 76.2, Version: 1},
		{ID: b, Status: ride.StatusMatching, PickupLatitude: 9.9, PickupLongitude: 76.2, Version: 1},
	}}
	store := newMockDemandStore()
	svc := NewDemandRecoveryService(repo, geo.NewH3Service(8, 1), store, nil)
	svc.SetBatchSize(1)
	for i := range 3 {
		result, err := svc.RebuildDemand(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if result.More != (i < 2) {
			t.Fatalf("page %d more=%t", i, result.More)
		}
	}
	cell, _ := geo.NewH3Service(8, 1).CellForLocation(9.9, 76.2)
	if got := len(store.added[cell]); got != 2 {
		t.Fatalf("demand membership=%d", got)
	}
}
