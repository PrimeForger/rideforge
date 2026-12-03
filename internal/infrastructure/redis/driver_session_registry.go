package redis

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	goredis "github.com/redis/go-redis/v9"
)

// DriverSession is an ephemeral routing hint. It is never an authority for
// offer eligibility or driver authentication.
type DriverSession struct {
	InstanceID uuid.UUID
	SessionID  uuid.UUID
}

type DriverSessionRegistry struct {
	client *Client
	ttl    time.Duration
}

func NewDriverSessionRegistry(client *Client, ttl time.Duration) *DriverSessionRegistry {
	return &DriverSessionRegistry{client: client, ttl: ttl}
}

func driverSessionKey(driverID uuid.UUID) string {
	return "driver:session:" + driverID.String()
}

func driverLocationSessionKey(driverID uuid.UUID) string {
	return "driver:location_session:" + driverID.String()
}

func (s DriverSession) encoded() string {
	return s.InstanceID.String() + ":" + s.SessionID.String()
}

func (r *DriverSessionRegistry) Register(ctx context.Context, driverID uuid.UUID, session DriverSession) error {
	return r.register(ctx, driverSessionKey(driverID), driverID, session)
}

func (r *DriverSessionRegistry) RegisterLocation(ctx context.Context, driverID uuid.UUID, session DriverSession) error {
	return r.register(ctx, driverLocationSessionKey(driverID), driverID, session)
}

func (r *DriverSessionRegistry) register(ctx context.Context, key string, driverID uuid.UUID, session DriverSession) error {
	if driverID == uuid.Nil || session.InstanceID == uuid.Nil || session.SessionID == uuid.Nil || r.ttl <= 0 {
		return errors.New("invalid driver session registration")
	}
	if err := r.client.GetRaw().Set(ctx, key, session.encoded(), r.ttl).Err(); err != nil {
		return fmt.Errorf("register driver session: %w", err)
	}
	return nil
}

func (r *DriverSessionRegistry) Lookup(ctx context.Context, driverID uuid.UUID) (*DriverSession, error) {
	raw, err := r.client.GetRaw().Get(ctx, driverSessionKey(driverID)).Result()
	if errors.Is(err, goredis.Nil) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lookup driver session: %w", err)
	}
	parts := strings.Split(raw, ":")
	if len(parts) != 2 {
		return nil, errors.New("malformed driver session route")
	}
	instanceID, err := uuid.Parse(parts[0])
	if err != nil {
		return nil, fmt.Errorf("parse driver session instance: %w", err)
	}
	sessionID, err := uuid.Parse(parts[1])
	if err != nil {
		return nil, fmt.Errorf("parse driver session ID: %w", err)
	}
	return &DriverSession{InstanceID: instanceID, SessionID: sessionID}, nil
}

var refreshDriverSession = goredis.NewScript(`
if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
return redis.call('PEXPIRE', KEYS[1], ARGV[2])
`)

func (r *DriverSessionRegistry) Refresh(ctx context.Context, driverID uuid.UUID, session DriverSession) (bool, error) {
	return r.refresh(ctx, driverSessionKey(driverID), session)
}

func (r *DriverSessionRegistry) RefreshLocation(ctx context.Context, driverID uuid.UUID, session DriverSession) (bool, error) {
	return r.refresh(ctx, driverLocationSessionKey(driverID), session)
}

func (r *DriverSessionRegistry) refresh(ctx context.Context, key string, session DriverSession) (bool, error) {
	result, err := refreshDriverSession.Run(ctx, r.client.GetRaw(), []string{key}, session.encoded(), r.ttl.Milliseconds()).Int()
	if err != nil {
		return false, fmt.Errorf("refresh driver session: %w", err)
	}
	return result == 1, nil
}

var removeDriverSession = goredis.NewScript(`
if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
return redis.call('DEL', KEYS[1])
`)

func (r *DriverSessionRegistry) Remove(ctx context.Context, driverID uuid.UUID, session DriverSession) (bool, error) {
	return r.remove(ctx, driverSessionKey(driverID), session)
}

func (r *DriverSessionRegistry) RemoveLocation(ctx context.Context, driverID uuid.UUID, session DriverSession) (bool, error) {
	return r.remove(ctx, driverLocationSessionKey(driverID), session)
}

func (r *DriverSessionRegistry) remove(ctx context.Context, key string, session DriverSession) (bool, error) {
	result, err := removeDriverSession.Run(ctx, r.client.GetRaw(), []string{key}, session.encoded()).Int()
	if err != nil {
		return false, fmt.Errorf("remove driver session: %w", err)
	}
	return result == 1, nil
}
