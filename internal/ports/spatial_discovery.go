package ports

import "github.com/google/uuid"

// NearbyDriver is a derived geographic discovery result. It does not imply
// serviceability or operating authorization.
type NearbyDriver struct {
	ID       uuid.UUID
	Distance float64 // Kilometers from the search coordinate.
}
