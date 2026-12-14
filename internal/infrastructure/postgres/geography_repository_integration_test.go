package postgres_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/postgres"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/ashadashraf/ride-hail-app/internal/testsupport/identityfixture"
	"github.com/google/uuid"
)

func TestGeographicResolutionRoutesAndDriverGrantsAgainstPostGIS(t *testing.T) {
	db, _, _ := dispatchTestDB(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	country, regionA, regionB := uuid.New(), uuid.New(), uuid.New()
	areaA, areaB, route, driverID := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	polyA := `MULTIPOLYGON(((-0.5 -0.5,2 -0.5,2 2,-0.5 2,-0.5 -0.5)))`
	polyB := `MULTIPOLYGON(((2 -0.5,4 -0.5,4 2,2 2,2 -0.5)))`
	areaPolyA := `MULTIPOLYGON(((-0.2 -0.2,1.8 -0.2,1.8 1.8,-0.2 1.8,-0.2 -0.2)))`
	areaPolyB := `MULTIPOLYGON(((2.2 -0.2,3.2 -0.2,3.2 1.8,2.2 1.8,2.2 -0.2)))`
	steps := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO countries (id,code,name) VALUES ($1,$2,$2)`, []any{country, country.String()}},
		{`INSERT INTO administrative_regions (id,country_id,code,name,boundary) VALUES ($1,$2,$3,$3,ST_Multi(ST_GeomFromText($4,4326)))`, []any{regionA, country, regionA.String(), polyA}},
		{`INSERT INTO administrative_regions (id,country_id,code,name,boundary) VALUES ($1,$2,$3,$3,ST_Multi(ST_GeomFromText($4,4326)))`, []any{regionB, country, regionB.String(), polyB}},
		{`INSERT INTO service_areas (id,name,boundary,status) VALUES ($1,$2,ST_Multi(ST_GeomFromText($3,4326)),'ACTIVE')`, []any{areaA, areaA.String(), areaPolyA}},
		{`INSERT INTO service_areas (id,name,boundary,status) VALUES ($1,$2,ST_Multi(ST_GeomFromText($3,4326)),'ACTIVE')`, []any{areaB, areaB.String(), areaPolyB}},
		{`INSERT INTO service_area_routes (id,origin_area_id,destination_area_id,active) VALUES ($1,$2,$3,true)`, []any{route, areaA, areaB}},
		{`INSERT INTO drivers (id,status) VALUES ($1,'ONLINE')`, []any{driverID}},
		{`INSERT INTO driver_region_authorizations (driver_id,administrative_region_id,active) VALUES ($1,$2,true)`, []any{driverID, regionA}},
		{`INSERT INTO driver_region_authorizations (driver_id,administrative_region_id,active) VALUES ($1,$2,true)`, []any{driverID, regionB}},
	}
	for _, step := range steps {
		if _, err := db.ExecContext(ctx, step.query, step.args...); err != nil {
			t.Fatal(err)
		}
	}
	identityfixture.ApproveDriver(t, db, driverID)
	t.Cleanup(func() {
		cleanupCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		for _, step := range []struct {
			query string
			arg   any
		}{
			{`DELETE FROM driver_region_authorizations WHERE driver_id=$1`, driverID},
			{`DELETE FROM drivers WHERE id=$1`, driverID},
			{`DELETE FROM service_area_routes WHERE id=$1`, route},
			{`DELETE FROM service_areas WHERE id=$1`, areaA},
			{`DELETE FROM service_areas WHERE id=$1`, areaB},
			{`DELETE FROM administrative_regions WHERE id=$1`, regionA},
			{`DELETE FROM administrative_regions WHERE id=$1`, regionB},
			{`DELETE FROM countries WHERE id=$1`, country},
		} {
			_, _ = db.ExecContext(cleanupCtx, step.query, step.arg)
		}
	})
	repo := postgres.NewPostGISResolver(db)
	policy := postgres.NewServiceAreaPolicyRepository(repo)
	authorization := postgres.NewDriverAuthorizationRepository(db)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	pickup, err := repo.ResolveTx(ctx, tx, 0, 0)
	if err != nil || pickup != (ports.ResolvedLocation{RegionID: regionA, AreaID: areaA}) {
		t.Fatalf("zero coordinate resolution: %+v %v", pickup, err)
	}
	destination, err := repo.ResolveTx(ctx, tx, 1, 3)
	if err != nil || destination != (ports.ResolvedLocation{RegionID: regionB, AreaID: areaB}) {
		t.Fatalf("second market resolution: %+v %v", destination, err)
	}
	if _, err := repo.ResolveTx(ctx, tx, 1, 2); !errors.Is(err, ports.ErrGeographyAmbiguous) {
		t.Fatalf("shared administrative edge: %v", err)
	}
	if _, err := repo.ResolveTx(ctx, tx, 50, 50); !errors.Is(err, ports.ErrGeographyUnresolved) {
		t.Fatalf("unknown coordinate: %v", err)
	}
	rideGeo := ports.RideGeography{Pickup: pickup, Destination: destination, PickupLat: 0, PickupLng: 0, DestinationLat: 1, DestinationLng: 3}
	if err := policy.ValidateRouteTx(ctx, tx, rideGeo); err != nil {
		t.Fatal(err)
	}
	allowed, err := authorization.EligibleDrivers(ctx, rideGeo, []uuid.UUID{driverID, uuid.New()})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := allowed[driverID]; !ok || len(allowed) != 1 {
		t.Fatalf("batch grants: %+v", allowed)
	}
	if err := authorization.CheckDriverTx(ctx, tx, rideGeo, driverID); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE driver_region_authorizations SET active=false WHERE driver_id=$1 AND administrative_region_id=$2`, driverID, regionB); err != nil {
		t.Fatal(err)
	}
	tx2, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx2.Rollback()
	if err := authorization.CheckDriverTx(ctx, tx2, rideGeo, driverID); !errors.Is(err, ports.ErrDriverUnauthorized) {
		t.Fatalf("revoked grant: %v", err)
	}
	if err := tx2.Rollback(); err != nil {
		t.Fatal(err)
	}

	// An inactive area does not make a destination serviceable. An explicit
	// origin-to-region policy can still allow that destination.
	tx3, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx3.Rollback()
	inactiveArea, overlappingArea, regionRoute := uuid.New(), uuid.New(), uuid.New()
	if _, err := tx3.ExecContext(ctx, `INSERT INTO service_areas (id,name,boundary,status)
		VALUES ($1,'inactive fixture',ST_Multi(ST_GeomFromText('MULTIPOLYGON(((3.3 0.3,3.9 0.3,3.9 1.7,3.3 1.7,3.3 0.3)))',4326)),'INACTIVE')`, inactiveArea); err != nil {
		t.Fatal(err)
	}
	outsideArea, err := repo.ResolveTx(ctx, tx3, 1, 3.5)
	if err != nil || outsideArea != (ports.ResolvedLocation{RegionID: regionB, AreaID: inactiveArea}) {
		t.Fatalf("inactive destination area: %+v %v", outsideArea, err)
	}
	inactivePickup := rideGeo
	inactivePickup.Pickup = outsideArea
	inactivePickup.PickupLng = 3.5
	if err := policy.ValidateRouteTx(ctx, tx3, inactivePickup); !errors.Is(err, ports.ErrAreaUnsupported) {
		t.Fatalf("inactive pickup area: %v", err)
	}
	outsideRide := rideGeo
	outsideRide.Destination = outsideArea
	outsideRide.DestinationLng = 3.5
	if err := policy.ValidateRouteTx(ctx, tx3, outsideRide); !errors.Is(err, ports.ErrAreaUnsupported) {
		t.Fatalf("unconfigured outside-area destination: %v", err)
	}
	if _, err := tx3.ExecContext(ctx, `INSERT INTO service_area_routes (id,origin_area_id,destination_region_id,active)
		VALUES ($1,$2,$3,true)`, regionRoute, areaA, regionB); err != nil {
		t.Fatal(err)
	}
	if err := policy.ValidateRouteTx(ctx, tx3, outsideRide); err != nil {
		t.Fatalf("explicit region destination: %v", err)
	}
	if _, err := tx3.ExecContext(ctx, `UPDATE service_area_routes SET active=false WHERE id=$1`, regionRoute); err != nil {
		t.Fatal(err)
	}
	if err := policy.ValidateRouteTx(ctx, tx3, outsideRide); !errors.Is(err, ports.ErrAreaUnsupported) {
		t.Fatalf("deactivated route: %v", err)
	}
	if _, err := tx3.ExecContext(ctx, `INSERT INTO service_areas (id,name,boundary,status)
		VALUES ($1,'overlap fixture',ST_Multi(ST_GeomFromText('MULTIPOLYGON(((-0.1 -0.1,0.5 -0.1,0.5 0.5,-0.1 0.5,-0.1 -0.1)))',4326)),'ACTIVE')`, overlappingArea); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.ResolveTx(ctx, tx3, 0, 0); !errors.Is(err, ports.ErrGeographyAmbiguous) {
		t.Fatalf("overlapping active areas: %v", err)
	}
}
