package redis

import (
	"context"
	"fmt"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis/scripts"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

// const h3DriverCellPrefix = "drivers:h3:"
// const driverH3CellPrefix = "driver:h3_cell:"

var h3Tracer = otel.Tracer("infra.h3")

type DriverCellUpdateStatus = ports.DriverCellUpdateStatus

const (
	DriverCellUnchanged = ports.DriverCellUnchanged
	DriverCellMoved     = ports.DriverCellMoved
	DriverCellAdded     = ports.DriverCellAdded
	DriverCellSkipped   = ports.DriverCellSkipped
)

type DriverCellUpdateResult = ports.CellUpdateResult
type RemoveDriverResult = ports.DriverRemoveResult

type H3DriverIndexOptions struct {
	DriverCellTTL time.Duration
}

type H3DriverIndex struct {
	client  *Client
	options H3DriverIndexOptions
}

var eligibleH3CellMembers = goredis.NewScript(`
local eligible = {}
for i = 6, #ARGV do
  local id = ARGV[i]
  local mapping = redis.call('GET', ARGV[2] .. id)
  local hash = ARGV[3] .. id
  local updated = tonumber(redis.call('HGET', hash, 'location_updated_at'))
  if mapping == ARGV[1] and redis.call('HGET', hash, 'status') == 'ONLINE'
    and redis.call('GET', 'driver:location_session:' .. id) == redis.call('HGET', hash, 'location_session')
    and updated and updated >= tonumber(redis.call('TIME')[1]) - tonumber(ARGV[5])
    and redis.call('EXISTS', ARGV[4] .. id) == 1 then
    table.insert(eligible, id)
  else
    redis.call('SREM', KEYS[1], id)
  end
end
return eligible
`)

func NewH3DriverIndex(
	client *Client,
	options H3DriverIndexOptions,
) *H3DriverIndex {
	return &H3DriverIndex{
		client:  client,
		options: options,
	}
}

func driverH3CellKey(driverID uuid.UUID) string {
	return driverH3CellPrefix + driverID.String()
}

func h3CellDriversKey(cell string) string {
	return h3CellDriversPrefix + cell
}

func (i *H3DriverIndex) UpdateDriverCell(
	ctx context.Context,
	driverID uuid.UUID,
	newCell string,
	lat, lng float64,
	statusRevision int64,
) (DriverCellUpdateResult, error) {

	ctx, span := h3Tracer.Start(ctx, "h3.cell.update")
	defer span.End()

	span.SetAttributes(
		attribute.String("driver.id", driverID.String()),
		attribute.String("h3.new_cell", newCell),
	)

	mappingKey := driverH3CellKey(driverID)
	newCellKey := h3CellDriversKey(newCell)

	raw, err := scripts.UpdateDriverCellScript.Run(
		ctx,
		i.client.GetRaw(),
		[]string{
			mappingKey,
			newCellKey,
			"driver:" + driverID.String(),
			"driver:heartbeat:" + driverID.String(),
		},
		driverID.String(),
		newCell,
		int(i.options.DriverCellTTL.Seconds()),
		h3CellDriversPrefix,
		lat,
		lng,
		statusRevision,
		int(i.options.DriverCellTTL.Seconds()),
	).Result()

	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "update_driver_cell_failed")
		return DriverCellUpdateResult{}, err
	}

	result, err := scripts.DecodeDriverCellScriptResult(raw)
	if err != nil {
		span.RecordError(err)
		span.SetStatus(codes.Error, "decode_driver_cell_result_failed")
		return DriverCellUpdateResult{}, err
	}

	updateResult := DriverCellUpdateResult{
		NewCell: newCell,
		OldCell: result.OldCell,
	}

	if result.OldCell != "" {
		span.SetAttributes(
			attribute.String("h3.old_cell", result.OldCell),
		)
	}

	switch result.Status {

	case scripts.DriverCellScriptAdded:
		updateResult.Status = DriverCellAdded
		observability.H3CellUpdatesTotal.WithLabelValues("added").Inc()
		span.SetAttributes(attribute.String("h3.update_status", "added"))
	case scripts.DriverCellScriptMoved:
		updateResult.Status = DriverCellMoved
		observability.H3CellUpdatesTotal.WithLabelValues("moved").Inc()
		span.SetAttributes(attribute.String("h3.update_status", "moved"))
	case scripts.DriverCellScriptUnchanged:
		updateResult.Status = DriverCellUnchanged
		observability.H3CellUpdatesTotal.WithLabelValues("unchanged").Inc()
		span.SetAttributes(attribute.String("h3.update_status", "unchanged"))
	case scripts.DriverCellScriptSkipped:
		updateResult.Status = DriverCellSkipped
	default:
		err := fmt.Errorf("unknown driver cell update status: %d", result.Status)
		observability.H3CellUpdatesTotal.WithLabelValues("error").Inc()
		span.RecordError(err)
		span.SetStatus(codes.Error, "unknown_update_status")
		return DriverCellUpdateResult{}, err
	}

	span.SetStatus(codes.Ok, "cell_updated")

	return updateResult, nil
}

func (i *H3DriverIndex) RemoveDriver(
	ctx context.Context,
	driverID uuid.UUID,
) (RemoveDriverResult, error) {

	ctx, span := h3Tracer.Start(ctx, "h3.cell.remove")
	defer span.End()

	span.SetAttributes(
		attribute.String("driver.id", driverID.String()),
	)

	mappingKey := driverH3CellKey(driverID)

	raw, err := scripts.RemoveDriverCellScript.Run(
		ctx,
		i.client.GetRaw(),
		[]string{
			mappingKey,
		},
		driverID.String(),
		h3CellDriversPrefix,
	).Result()

	if err != nil {
		observability.H3DriverRemovalsTotal.WithLabelValues("error").Inc()
		span.RecordError(err)
		span.SetStatus(codes.Error, "remove_driver_cell_failed")
		return RemoveDriverResult{}, err
	}

	result, err := scripts.DecodeRemoveDriverCellScriptResult(raw)
	if err != nil {
		observability.H3DriverRemovalsTotal.WithLabelValues("error").Inc()
		span.RecordError(err)
		span.SetStatus(codes.Error, "decode_remove_driver_cell_result_failed")
		return RemoveDriverResult{}, err
	}

	removeResult := RemoveDriverResult{
		Removed: result.Status == scripts.DriverCellRemoved,
		OldCell: result.Cell,
	}

	if removeResult.Removed {
		observability.H3DriverRemovalsTotal.WithLabelValues("success").Inc()
	} else {
		observability.H3DriverRemovalsTotal.WithLabelValues("not_found").Inc()
	}

	if result.Cell != "" {
		span.SetAttributes(
			attribute.String("h3.old_cell", result.Cell),
		)
	}

	span.SetAttributes(
		attribute.Bool("h3.removed", removeResult.Removed),
	)

	span.SetStatus(codes.Ok, "driver_removed")

	return removeResult, nil
}

// func (i *H3DriverIndex) UpdateDriverCell(
// 	ctx context.Context,
// 	driverID uuid.UUID,
// 	newCell string,
// ) error {
// 	currentCellKey := driverH3CellKey(driverID)

// 	oldCell, err := i.client.GetRaw().Get(ctx, currentCellKey).Result()
// 	if err != nil && err != goredis.Nil {
// 		return err
// 	}

// 	pipe := i.client.GetRaw().TxPipeline()

// 	if oldCell != "" && oldCell != newCell {
// 		pipe.SRem(ctx, h3CellDriversKey(oldCell), driverID.String())
// 	}

// 	pipe.SAdd(ctx, h3CellDriversKey(newCell), driverID.String())
// 	pipe.Expire(ctx, h3CellDriversKey(newCell), i.options.DriverCellTTL)

// 	pipe.Set(ctx, currentCellKey, newCell, i.options.DriverCellTTL)

// 	_, err = pipe.Exec(ctx)
// 	return err
// }

// func (i *H3DriverIndex) RemoveDriver(
// 	ctx context.Context,
// 	driverID uuid.UUID,
// ) error {
// 	currentCellKey := driverH3CellKey(driverID)

// 	oldCell, err := i.client.GetRaw().Get(ctx, currentCellKey).Result()
// 	if err != nil && err != goredis.Nil {
// 		return err
// 	}

// 	pipe := i.client.GetRaw().TxPipeline()

// 	if oldCell != "" {
// 		pipe.SRem(ctx, h3CellDriversKey(oldCell), driverID.String())
// 	}

// 	pipe.Del(ctx, currentCellKey)

// 	_, err = pipe.Exec(ctx)
// 	return err
// }

// CellMembers samples at most limit distinct raw members. Unlike SSCAN COUNT,
// positive SRANDMEMBER COUNT bounds the number of returned set members.
// It does not guarantee nearest or exhaustive membership selection.
func (i *H3DriverIndex) CellMembers(ctx context.Context, cell string, limit int) ([]string, error) {
	if limit < 1 || limit > 2000 {
		return nil, fmt.Errorf("H3 raw limit must be 1..2000")
	}
	return i.client.GetRaw().SRandMemberN(ctx, h3CellDriversKey(cell), int64(limit)).Result()
}

// GetDriversInCells is also used by location/occupancy callers. Its total raw
// transfer is bounded even if every sampled member is stale.
func (i *H3DriverIndex) GetDriversInCells(ctx context.Context, cells []string, limit int) ([]uuid.UUID, error) {
	if limit == 0 {
		limit = 200
	}
	if limit < 1 || limit > 2000 {
		return nil, fmt.Errorf("H3 lookup limit must be 1..2000")
	}
	remaining := limit
	result := make([]uuid.UUID, 0, limit)
	seen := map[uuid.UUID]struct{}{}
	for _, cell := range cells[:min(len(cells), 150)] {
		if remaining == 0 {
			break
		}
		members, err := i.CellMembers(ctx, cell, remaining)
		if err != nil {
			return nil, err
		}
		remaining -= len(members)
		if len(members) == 0 {
			continue
		}
		args := []any{cell, driverH3CellPrefix, "driver:", "driver:heartbeat:", int(i.options.DriverCellTTL.Seconds())}
		for _, member := range members {
			args = append(args, member)
		}
		valid, err := eligibleH3CellMembers.Run(ctx, i.client.GetRaw(), []string{h3CellDriversKey(cell)}, args...).StringSlice()
		if err != nil {
			return nil, err
		}
		for _, raw := range valid {
			if id, err := uuid.Parse(raw); err == nil && id != uuid.Nil {
				if _, ok := seen[id]; !ok {
					seen[id] = struct{}{}
					result = append(result, id)
				}
			}
		}
	}
	return result, nil
}
