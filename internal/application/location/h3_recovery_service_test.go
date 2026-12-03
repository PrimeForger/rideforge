package location

import (
	"context"
	"errors"
	"testing"

	"github.com/ashadashraf/ride-hail-app/internal/domain/driver"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type recoveryRepoFake struct {
	ports.DriverRepository
	drivers []*driver.Driver
	err     error
}

func (r *recoveryRepoFake) ListDriverStatusPage(_ context.Context, after uuid.UUID, limit int) ([]*driver.Driver, error) {
	if r.err != nil {
		return nil, r.err
	}
	var result []*driver.Driver
	for _, d := range r.drivers {
		if d.ID.String() > after.String() {
			result = append(result, d)
		}
	}
	if len(result) > limit {
		result = result[:limit]
	}
	return result, nil
}

type recoverySpatialFake struct {
	snapshot    ports.AcceptedLocation
	hasLocation bool
	ensure      bool
	err         error
	repaired    []uuid.UUID
	status      []string
	sweeps      int
}

func (f *recoverySpatialFake) EnsureOnline(context.Context, uuid.UUID, int64) (bool, error) {
	return f.ensure, f.err
}
func (f *recoverySpatialFake) ApplyStatus(_ context.Context, _ uuid.UUID, status string, _ int64) (bool, error) {
	f.status = append(f.status, status)
	return true, f.err
}
func (f *recoverySpatialFake) ReadAcceptedLocation(context.Context, uuid.UUID) (ports.AcceptedLocation, bool, error) {
	return f.snapshot, f.hasLocation, f.err
}
func (f *recoverySpatialFake) RepairAcceptedLocation(_ context.Context, id uuid.UUID, _ ports.AcceptedLocation, _ string) (bool, error) {
	f.repaired = append(f.repaired, id)
	return true, f.err
}
func (f *recoverySpatialFake) SweepSpatialPage(context.Context, int64) (int, error) {
	f.sweeps++
	return 0, f.err
}

type recoveryH3Fake struct{ err error }

func (h recoveryH3Fake) CellForLocation(float64, float64) (string, error) { return "cell", h.err }

func TestH3RecoveryRequiresAcceptedLocation(t *testing.T) {
	id := uuid.New()
	repo := &recoveryRepoFake{drivers: []*driver.Driver{{ID: id, Status: driver.StatusOnline, StatusRevision: 2, Lat: 12, Lng: 77}}}
	spatial := &recoverySpatialFake{ensure: true}
	svc := NewH3RecoveryService(repo, recoveryH3Fake{}, spatial, nil)
	result, err := svc.RebuildIndex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.RestoredDrivers != 0 || result.SkippedDrivers != 1 || len(spatial.repaired) != 0 {
		t.Fatalf("historical coordinates restored: %+v", result)
	}
	if spatial.sweeps != 1 {
		t.Fatal("spatial orphan sweep did not run")
	}
}

func TestH3RecoveryProjectsStatusAndFencesSnapshot(t *testing.T) {
	online := uuid.New()
	offline := uuid.New()
	repo := &recoveryRepoFake{drivers: []*driver.Driver{
		{ID: online, Status: driver.StatusOnline, StatusRevision: 3},
		{ID: offline, Status: driver.StatusOffline, StatusRevision: 4},
	}}
	spatial := &recoverySpatialFake{ensure: true, hasLocation: true,
		snapshot: ports.AcceptedLocation{Latitude: 12, Longitude: 77, Session: "s", Sequence: 1, StatusRevision: 2}}
	svc := NewH3RecoveryService(repo, recoveryH3Fake{}, spatial, nil)
	result, err := svc.RebuildIndex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.RestoredDrivers != 0 || len(spatial.repaired) != 0 {
		t.Fatalf("stale snapshot repaired: %+v", result)
	}
	if len(spatial.status) != 1 || spatial.status[0] != "OFFLINE" {
		t.Fatalf("status projections = %v", spatial.status)
	}
	spatial.snapshot.StatusRevision = 3
	result, err = svc.RebuildIndex(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if result.RestoredDrivers != 1 || len(spatial.repaired) != 1 {
		t.Fatalf("fresh snapshot not repaired: %+v", result)
	}
}

func TestH3RecoverySurfacesFailures(t *testing.T) {
	failure := errors.New("dependency unavailable")
	t.Run("PostgreSQL", func(t *testing.T) {
		svc := NewH3RecoveryService(&recoveryRepoFake{err: failure}, recoveryH3Fake{}, &recoverySpatialFake{}, nil)
		if _, err := svc.RebuildIndex(context.Background()); !errors.Is(err, failure) {
			t.Fatalf("error = %v", err)
		}
	})
	t.Run("Redis", func(t *testing.T) {
		repo := &recoveryRepoFake{drivers: []*driver.Driver{{ID: uuid.New(), Status: driver.StatusOnline}}}
		svc := NewH3RecoveryService(repo, recoveryH3Fake{}, &recoverySpatialFake{err: failure}, nil)
		if _, err := svc.RebuildIndex(context.Background()); !errors.Is(err, failure) {
			t.Fatalf("error = %v", err)
		}
	})
}

func TestH3RecoveryPagesAndResumes(t *testing.T) {
	a := uuid.MustParse("10000000-0000-4000-8000-000000000001")
	b := uuid.MustParse("20000000-0000-4000-8000-000000000002")
	repo := &recoveryRepoFake{drivers: []*driver.Driver{{ID: a, Status: driver.StatusOffline}, {ID: b, Status: driver.StatusBusy}}}
	spatial := &recoverySpatialFake{}
	svc := NewH3RecoveryService(repo, recoveryH3Fake{}, spatial, nil)
	svc.SetBatchSize(1)
	for i, wantMore := range []bool{true, true, false} {
		result, err := svc.RebuildIndex(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if result.More != wantMore {
			t.Fatalf("page %d more=%t, want %t", i, result.More, wantMore)
		}
	}
	if len(spatial.status) != 2 {
		t.Fatalf("status projections=%v", spatial.status)
	}
}
