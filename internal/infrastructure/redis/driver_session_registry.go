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

// RegisterConnection installs the socket and its initial location owner together.
// A transport retry keeps its original predecessor, so it cannot replace a newer
// connection after a lost reply. HTTP location sessions remain independent.
func (r *DriverSessionRegistry) RegisterConnection(ctx context.Context, driverID uuid.UUID, session DriverSession) error {
	return r.registerKeys(ctx, []string{driverSessionKey(driverID), driverLocationSessionKey(driverID)}, driverID, session)
}

var registerDriverSession = goredis.NewScript(`
local current = redis.call('GET', KEYS[1]) or ''
if current == ARGV[1] then return 1 end
if current ~= ARGV[2] then return 0 end
for _, key in ipairs(KEYS) do
    redis.call('SET', key, ARGV[1], 'PX', ARGV[3])
end
return 1
`)

func (r *DriverSessionRegistry) register(ctx context.Context, key string, driverID uuid.UUID, session DriverSession) error {
	return r.registerKeys(ctx, []string{key}, driverID, session)
}

func (r *DriverSessionRegistry) registerKeys(ctx context.Context, keys []string, driverID uuid.UUID, session DriverSession) error {
	if driverID == uuid.Nil || session.InstanceID == uuid.Nil || session.SessionID == uuid.Nil || r.ttl.Milliseconds() <= 0 {
		return errors.New("invalid driver session registration")
	}
	previous, err := r.client.GetRaw().Get(ctx, keys[0]).Result()
	if err != nil && !errors.Is(err, goredis.Nil) {
		return fmt.Errorf("read preceding driver session: %w", err)
	}
	installed, err := registerDriverSession.Run(ctx, r.client.GetRaw(), keys, session.encoded(), previous, r.ttl.Milliseconds()).Int()
	if err != nil {
		return fmt.Errorf("register driver session: %w", err)
	}
	if installed != 1 {
		return errors.New("driver session superseded during registration")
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
