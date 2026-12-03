package redis

import (
	"context"
	"fmt"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis/scripts"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

type DemandStoreOptions struct{ DemandTTL time.Duration }

type RedisDemandStore struct {
	client  *Client
	options DemandStoreOptions
}

var _ ports.CellDemandStore = (*RedisDemandStore)(nil)

func NewRedisDemandStore(client *Client, options DemandStoreOptions) *RedisDemandStore {
	if options.DemandTTL <= 0 {
		options.DemandTTL = 30 * time.Minute
	}
	return &RedisDemandStore{client: client, options: options}
}

func rideDemandKey(id uuid.UUID) string  { return rideDemandPrefix + id.String() }
func h3CellDemandKey(cell string) string { return h3CellDemandPrefix + cell + h3CellDemandSuffix }

func (s *RedisDemandStore) ListDemandCells(ctx context.Context) ([]string, error) {
	cells, err := s.client.GetRaw().SMembers(ctx, demandCellRegistryKey).Result()
	if err != nil {
		return nil, fmt.Errorf("list demand cells: %w", err)
	}
	return cells, nil
}

func (s *RedisDemandStore) GetCellDemand(ctx context.Context, cell string) (int, error) {
	if cell == "" {
		return 0, fmt.Errorf("demand cell is required")
	}
	raw, err := scripts.GetAndPruneCellDemandScript.Run(ctx, s.client.GetRaw(), []string{h3CellDemandKey(cell)}, time.Now().Add(-s.options.DemandTTL).Unix()).Int64()
	if err != nil {
		return 0, fmt.Errorf("get cell demand: %w", err)
	}
	return int(raw), nil
}

func (s *RedisDemandStore) GetMultiCellDemand(ctx context.Context, cells []string) (map[string]int, error) {
	result := make(map[string]int, len(cells))
	if len(cells) == 0 {
		return result, nil
	}
	pipe := s.client.GetRaw().Pipeline()
	cmds := make([]*goredis.Cmd, len(cells))
	cutoff := time.Now().Add(-s.options.DemandTTL).Unix()
	for i, cell := range cells {
		if cell == "" {
			return nil, fmt.Errorf("demand cell is required")
		}
		cmds[i] = scripts.GetAndPruneCellDemandScript.Eval(ctx, pipe, []string{h3CellDemandKey(cell)}, cutoff)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, fmt.Errorf("get multi-cell demand: %w", err)
	}
	for i, cell := range cells {
		n, err := cmds[i].Int64()
		if err != nil {
			return nil, fmt.Errorf("decode demand for cell %s: %w", cell, err)
		}
		result[cell] = int(n)
	}
	return result, nil
}
