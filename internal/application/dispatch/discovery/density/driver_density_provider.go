package density

import "context"

type DriverDensityProvider interface {
	DriverCountInRing(ctx context.Context, centerCell string, ring int, limit int) (drivers int, cells int, err error)
}
