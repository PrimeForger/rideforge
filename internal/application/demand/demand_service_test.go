package demand

import (
	"context"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/domain/ride"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/geo"
	"github.com/google/uuid"
)

type mockDemandStore struct {
	added    map[string]map[uuid.UUID]struct{}
	versions map[uuid.UUID]int
}

func newMockDemandStore() *mockDemandStore {
	return &mockDemandStore{added: make(map[string]map[uuid.UUID]struct{}), versions: make(map[uuid.UUID]int)}
}

func (m *mockDemandStore) ProjectRideDemand(_ context.Context, id uuid.UUID, version int, cell string, active bool) (bool, error) {
	if old, ok := m.versions[id]; ok && version < old {
		return false, nil
	}
	for _, members := range m.added {
		delete(members, id)
	}
	if active {
		if m.added[cell] == nil {
			m.added[cell] = make(map[uuid.UUID]struct{})
		}
		m.added[cell][id] = struct{}{}
	}
	m.versions[id] = version
	return true, nil
}
func (m *mockDemandStore) ScanDemandRides(context.Context, uint64, int64) ([]uuid.UUID, uint64, error) {
	var ids []uuid.UUID
	for _, members := range m.added {
		for id := range members {
			ids = append(ids, id)
		}
	}
	return ids, 0, nil
}
func (m *mockDemandStore) RemoveMissingRide(_ context.Context, id uuid.UUID) error {
	for _, members := range m.added {
		delete(members, id)
	}
	return nil
}
func (m *mockDemandStore) GetCellDemand(_ context.Context, cell string) (int, error) {
	return len(m.added[cell]), nil
}
func (m *mockDemandStore) GetMultiCellDemand(_ context.Context, cells []string) (map[string]int, error) {
	result := make(map[string]int, len(cells))
	for _, cell := range cells {
		result[cell] = len(m.added[cell])
	}
	return result, nil
}
func (m *mockDemandStore) ListDemandCells(context.Context) ([]string, error) {
	var cells []string
	for cell, members := range m.added {
		if len(members) > 0 {
			cells = append(cells, cell)
		}
	}
	return cells, nil
}

func TestDemandServiceProjectsCurrentRideState(t *testing.T) {
	id := uuid.New()
	r := &ride.Ride{ID: id, Version: 1, Status: ride.StatusRequested, PickupLatitude: 9.9, PickupLongitude: 76.2}
	repo := &demandRecoveryRideRepositoryFake{rides: []*ride.Ride{r}}
	store := newMockDemandStore()
	h3 := geo.NewH3Service(8, 1)
	service := NewDemandService(store, h3, repo, nil)
	ctx := context.Background()
	if err := service.ProjectRide(ctx, id); err != nil {
		t.Fatal(err)
	}
	cell, err := h3.CellForLocation(r.PickupLatitude, r.PickupLongitude)
	if err != nil {
		t.Fatal(err)
	}
	if count, err := service.GetCellDemand(ctx, cell); err != nil || count != 1 {
		t.Fatalf("active demand=%d err=%v", count, err)
	}
	r.Version = 2
	r.Status = ride.StatusAccepted
	if err := service.ProjectRide(ctx, id); err != nil {
		t.Fatal(err)
	}
	if count, err := service.GetCellDemand(ctx, cell); err != nil || count != 0 {
		t.Fatalf("accepted demand=%d err=%v", count, err)
	}
	if applied, err := store.ProjectRideDemand(ctx, id, 1, cell, true); err != nil || applied {
		t.Fatalf("stale projection applied=%t err=%v", applied, err)
	}
}

func TestDemandServiceRejectsInvalidActiveCoordinates(t *testing.T) {
	id := uuid.New()
	repo := &demandRecoveryRideRepositoryFake{rides: []*ride.Ride{{ID: id, Status: ride.StatusRequested, PickupLatitude: 91}}}
	service := NewDemandService(newMockDemandStore(), geo.NewH3Service(8, 1), repo, nil)
	if err := service.ProjectRide(context.Background(), id); err == nil {
		t.Fatal("invalid active coordinates were projected")
	}
}
