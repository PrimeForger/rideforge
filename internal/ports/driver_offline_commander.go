package ports

import (
	"context"

	"github.com/google/uuid"
)

type DriverOfflineCommander interface {
	GoOfflineIfOnline(ctx context.Context, driverID uuid.UUID, reason string) (bool, error)
}
