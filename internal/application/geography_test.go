package application

import (
	"context"
	"database/sql"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
)

// setupSyntheticRideArea adds only disposable test geography. It does not
// represent a real administrative or operational market.
func setupSyntheticRideArea(t *testing.T, db *sql.DB, lat, lng float64) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	country, region, area, route := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	boundary := fmt.Sprintf("MULTIPOLYGON(((%f %f,%f %f,%f %f,%f %f,%f %f)))",
		lng-.1, lat-.1, lng+.1, lat-.1, lng+.1, lat+.1, lng-.1, lat+.1, lng-.1, lat-.1)
	if _, err := db.ExecContext(ctx, `INSERT INTO countries (id, code, name) VALUES ($1,$2,$3)`, country, country.String(), country.String()); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO administrative_regions (id, country_id, code, name, boundary)
		VALUES ($1,$2,$3,$4,ST_Multi(ST_GeomFromText($5,4326)))`, region, country, region.String(), region.String(), boundary); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO service_areas (id,name,boundary,status)
		VALUES ($1,$2,ST_Multi(ST_GeomFromText($3,4326)),'ACTIVE')`, area, area.String(), boundary); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO service_area_routes (id,origin_area_id,destination_area_id,active)
		VALUES ($1,$2,$2,true)`, route, area); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		cleanupCtx, done := context.WithTimeout(context.Background(), 5*time.Second)
		defer done()
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM service_area_routes WHERE id=$1`, route)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM service_areas WHERE id=$1`, area)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM administrative_regions WHERE id=$1`, region)
		_, _ = db.ExecContext(cleanupCtx, `DELETE FROM countries WHERE id=$1`, country)
	})
}
