package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"github.com/lib/pq"
)

type PostGISResolver struct{ db *sql.DB }
type ServiceAreaPolicyRepository struct{ resolver ports.GeographicResolver }
type DriverAuthorizationRepository struct{ db *sql.DB }

func NewPostGISResolver(db *sql.DB) *PostGISResolver { return &PostGISResolver{db: db} }
func NewServiceAreaPolicyRepository(resolver ports.GeographicResolver) *ServiceAreaPolicyRepository {
	return &ServiceAreaPolicyRepository{resolver: resolver}
}
func NewDriverAuthorizationRepository(db *sql.DB) *DriverAuthorizationRepository {
	return &DriverAuthorizationRepository{db: db}
}

var (
	_ ports.GeographicResolver           = (*PostGISResolver)(nil)
	_ ports.ServiceAreaPolicy            = (*ServiceAreaPolicyRepository)(nil)
	_ ports.DriverOperatingAuthorization = (*DriverAuthorizationRepository)(nil)
)

// ResolveTx resolves a point independently in administrative and operational
// geometry. PostgreSQL row locks serialize this decision with boundary edits.
func (r *PostGISResolver) ResolveTx(ctx context.Context, tx *sql.Tx, lat, lng float64) (ports.ResolvedLocation, error) {
	regions, err := readCoveringIDs(ctx, tx, geographyCoveringRegions, lng, lat)
	if err != nil {
		return ports.ResolvedLocation{}, fmt.Errorf("resolve administrative region: %w", err)
	}
	if len(regions) == 0 {
		return ports.ResolvedLocation{}, ports.ErrGeographyUnresolved
	}
	if len(regions) > 1 {
		return ports.ResolvedLocation{}, ports.ErrGeographyAmbiguous
	}
	areas, err := readCoveringIDs(ctx, tx, geographyCoveringServiceAreas, lng, lat)
	if err != nil {
		return ports.ResolvedLocation{}, fmt.Errorf("resolve service area: %w", err)
	}
	if len(areas) > 1 {
		return ports.ResolvedLocation{}, ports.ErrGeographyAmbiguous
	}
	result := ports.ResolvedLocation{RegionID: regions[0]}
	if len(areas) == 1 {
		result.AreaID = areas[0]
	}
	return result, nil
}

func readCoveringIDs(ctx context.Context, tx *sql.Tx, query string, lng, lat float64) ([]uuid.UUID, error) {
	rows, err := tx.QueryContext(ctx, query, lng, lat)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := make([]uuid.UUID, 0, 2)
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *PostGISResolver) GetRideGeographyTx(ctx context.Context, tx *sql.Tx, rideID uuid.UUID) (ports.RideGeography, error) {
	var result ports.RideGeography
	var destLat, destLng sql.NullFloat64
	var pickupRegion, destRegion, pickupArea, destArea uuid.NullUUID
	err := tx.QueryRowContext(ctx, geographyGetRide, rideID).Scan(&result.PickupLat, &result.PickupLng,
		&destLat, &destLng, &pickupRegion, &destRegion, &pickupArea, &destArea)
	if err != nil {
		return result, fmt.Errorf("read ride geography: %w", err)
	}
	if !destLat.Valid || !destLng.Valid || !pickupRegion.Valid || !destRegion.Valid || !pickupArea.Valid {
		return result, ports.ErrGeographyUnresolved
	}
	result.DestinationLat, result.DestinationLng = destLat.Float64, destLng.Float64
	result.Pickup.RegionID, result.Destination.RegionID = pickupRegion.UUID, destRegion.UUID
	result.Pickup.AreaID = pickupArea.UUID
	if destArea.Valid {
		result.Destination.AreaID = destArea.UUID
	}
	return result, nil
}

func (r *ServiceAreaPolicyRepository) ValidateRouteTx(ctx context.Context, tx *sql.Tx, ride ports.RideGeography) error {
	if ride.Pickup.AreaID == uuid.Nil || ride.Pickup.RegionID == uuid.Nil || ride.Destination.RegionID == uuid.Nil {
		return ports.ErrAreaUnsupported
	}
	currentPickup, err := r.resolver.ResolveTx(ctx, tx, ride.PickupLat, ride.PickupLng)
	if err != nil {
		return err
	}
	currentDest, err := r.resolver.ResolveTx(ctx, tx, ride.DestinationLat, ride.DestinationLng)
	if err != nil {
		return err
	}
	if currentPickup != ride.Pickup || currentDest != ride.Destination {
		return ports.ErrAreaUnsupported
	}
	pickupActive, err := areaActiveTx(ctx, tx, ride.Pickup.AreaID)
	if err != nil {
		return err
	}
	if !pickupActive {
		return ports.ErrAreaUnsupported
	}
	var destinationArea uuid.UUID
	if ride.Destination.AreaID != uuid.Nil {
		destinationActive, err := areaActiveTx(ctx, tx, ride.Destination.AreaID)
		if err != nil {
			return err
		}
		if destinationActive {
			destinationArea = ride.Destination.AreaID
		}
	}
	var routeID uuid.UUID
	err = tx.QueryRowContext(ctx, geographyGetActiveRoute, ride.Pickup.AreaID, nullableUUID(destinationArea), ride.Destination.RegionID).Scan(&routeID)
	if errors.Is(err, sql.ErrNoRows) {
		return ports.ErrAreaUnsupported
	}
	if err != nil {
		return fmt.Errorf("validate service-area route: %w", err)
	}
	return nil
}

func areaActiveTx(ctx context.Context, tx *sql.Tx, areaID uuid.UUID) (bool, error) {
	var status string
	err := tx.QueryRowContext(ctx, geographyGetServiceAreaStatus, areaID).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ports.ErrAreaUnsupported
	}
	if err != nil {
		return false, fmt.Errorf("read service-area status: %w", err)
	}
	return status == "ACTIVE", nil
}

func (r *DriverAuthorizationRepository) EligibleDrivers(ctx context.Context, ride ports.RideGeography, ids []uuid.UUID) (map[uuid.UUID]struct{}, error) {
	allowed := make(map[uuid.UUID]struct{})
	if len(ids) == 0 {
		return allowed, nil
	}
	regions := requiredRegions(ride)
	rows, err := r.db.QueryContext(ctx, geographyGetEligibleDriverIDs, pq.Array(ids), pq.Array(regions), len(regions))
	if err != nil {
		return nil, fmt.Errorf("filter driver region authorizations: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		allowed[id] = struct{}{}
	}
	return allowed, rows.Err()
}

func (r *DriverAuthorizationRepository) CheckDriverTx(ctx context.Context, tx *sql.Tx, ride ports.RideGeography, driverID uuid.UUID) error {
	if err := lockOperationalDriver(ctx, tx, driverID); err != nil {
		return err
	}
	regions := requiredRegions(ride)
	rows, err := tx.QueryContext(ctx, geographyGetDriverAuthorizedRegions, driverID, pq.Array(regions))
	if err != nil {
		return fmt.Errorf("check driver operating authorization: %w", err)
	}
	defer rows.Close()
	seen := make(map[uuid.UUID]struct{}, len(regions))
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return err
		}
		seen[id] = struct{}{}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if len(seen) != len(regions) {
		return ports.ErrDriverUnauthorized
	}
	return nil
}

func requiredRegions(ride ports.RideGeography) []uuid.UUID {
	if ride.Pickup.RegionID == ride.Destination.RegionID {
		return []uuid.UUID{ride.Pickup.RegionID}
	}
	return []uuid.UUID{ride.Pickup.RegionID, ride.Destination.RegionID}
}

func nullableUUID(id uuid.UUID) any {
	if id == uuid.Nil {
		return nil
	}
	return id
}
