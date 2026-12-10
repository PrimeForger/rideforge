package realtime

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/config"
	redisinfra "github.com/ashadashraf/ride-hail-app/internal/infrastructure/redis"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	goredis "github.com/redis/go-redis/v9"
)

type registrationBarrier struct {
	entered, release  chan struct{}
	once, unblockOnce sync.Once
}

func newRegistrationBarrier() *registrationBarrier {
	return &registrationBarrier{entered: make(chan struct{}), release: make(chan struct{})}
}
func (b *registrationBarrier) unblock() { b.unblockOnce.Do(func() { close(b.release) }) }

type registrationPauseHook struct {
	barrier    *registrationBarrier
	owner, key string
}

func (h *registrationPauseHook) DialHook(next goredis.DialHook) goredis.DialHook { return next }
func (h *registrationPauseHook) ProcessPipelineHook(next goredis.ProcessPipelineHook) goredis.ProcessPipelineHook {
	return next
}
func (h *registrationPauseHook) ProcessHook(next goredis.ProcessHook) goredis.ProcessHook {
	return func(ctx context.Context, cmd goredis.Cmder) error {
		err := next(ctx, cmd)
		owner, key := false, false
		args := cmd.Args()
		if cmd.Name() == "set" && len(args) > 2 {
			owner = args[2] == h.owner
		} else if (cmd.Name() == "eval" || cmd.Name() == "evalsha") && len(args) > 3 {
			if keys, ok := args[2].(int); ok && len(args) > 3+keys {
				owner = args[3+keys] == h.owner
			}
		}
		for _, arg := range args {
			if text, ok := arg.(string); ok {
				key = key || text == h.key
			}
		}
		if err == nil && owner && key {
			h.barrier.once.Do(func() {
				close(h.barrier.entered)
				select {
				case <-h.barrier.release:
				case <-ctx.Done():
				}
			})
		}
		return err
	}
}

type welcomePauseConn struct {
	net.Conn
	barrier *registrationBarrier
	owner   string
	closed  chan struct{}
	once    sync.Once
}

func (c *welcomePauseConn) Write(p []byte) (int, error) {
	if bytes.Contains(p, []byte("driver.location.session")) && bytes.Contains(p, []byte(c.owner)) {
		c.barrier.once.Do(func() { close(c.barrier.entered) })
		select {
		case <-c.barrier.release:
		case <-c.closed:
			return 0, net.ErrClosed
		}
	}
	return c.Conn.Write(p)
}
func (c *welcomePauseConn) Close() error {
	c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

type welcomePauseListener struct {
	net.Listener
	barrier *registrationBarrier
	owner   string
}

func (l *welcomePauseListener) Accept() (net.Conn, error) {
	c, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &welcomePauseConn{Conn: c, barrier: l.barrier, owner: l.owner, closed: make(chan struct{})}, nil
}

type socketStartKey struct{}
type registrationOffers struct{ signal func(context.Context) }

func (*registrationOffers) GetEligible(context.Context, uuid.UUID, uuid.UUID) (*ports.EligibleOffer, error) {
	return nil, nil
}
func (r *registrationOffers) ListEligible(ctx context.Context, _ uuid.UUID, _ int) ([]ports.EligibleOffer, error) {
	r.signal(ctx)
	return nil, nil
}
func (*registrationOffers) ListEligiblePage(context.Context, uuid.UUID, uuid.UUID, int) ([]ports.EligibleOffer, error) {
	return nil, nil
}

func TestSocketRegistrationInterleavings(t *testing.T) {
	for _, scenario := range []string{"route_location_atomicity", "late_local_installation"} {
		t.Run(scenario, func(t *testing.T) { testSocketRegistrationInterleaving(t, scenario) })
	}
}

func testSocketRegistrationInterleaving(t *testing.T, scenario string) {
	addr := os.Getenv("RIDEFORGE_TEST_REDIS_ADDR")
	if addr == "" {
		if os.Getenv("RIDEFORGE_REQUIRE_REDIS_TESTS") == "1" {
			t.Fatal("Redis required")
		}
		t.Skip("Redis not configured")
	}
	rc, err := redisinfra.NewClient(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rc.GetRaw().Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	t.Cleanup(cancel)
	id := uuid.New()
	a := redisinfra.DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	b := redisinfra.DriverSession{InstanceID: uuid.New(), SessionID: uuid.New()}
	barrier := newRegistrationBarrier()
	defer barrier.unblock()
	if scenario == "route_location_atomicity" {
		rc.GetRaw().AddHook(&registrationPauseHook{barrier: barrier, owner: a.InstanceID.String() + ":" + a.SessionID.String(), key: "driver:session:" + id.String()})
	}
	hubA, hubB := NewHub(), NewHub()
	if scenario == "late_local_installation" {
		hubB = hubA
	}
	registry := redisinfra.NewDriverSessionRegistry(rc, time.Minute)
	phases := map[uuid.UUID]chan struct{}{a.SessionID: make(chan struct{}), b.SessionID: make(chan struct{})}
	var phaseMu sync.Mutex
	signal := func(c context.Context) {
		phaseMu.Lock()
		defer phaseMu.Unlock()
		if ch := phases[c.Value(socketStartKey{}).(uuid.UUID)]; ch != nil {
			select {
			case <-ch:
			default:
				close(ch)
			}
		}
	}
	reader := &registrationOffers{signal: signal}
	upgrader := websocket.Upgrader{}
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		session, hub := a, hubA
		if r.URL.Path == "/b" {
			session, hub = b, hubB
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		clientCtx := context.WithValue(ctx, socketStartKey{}, session.SessionID)
		defer signal(clientCtx)
		client := NewClient(id, session, conn, hub, nil, nil, registry, reader, nil, nil, &config.RealtimeConfig{})
		_ = client.Start(clientCtx)
	}))
	if scenario == "late_local_installation" {
		server.Listener = &welcomePauseListener{Listener: server.Listener, barrier: barrier, owner: a.SessionID.String()}
	}
	server.Start()
	t.Cleanup(func() { barrier.unblock(); cancel(); hubA.CloseAll(); hubB.CloseAll(); server.Close() })
	connect := func(path string) *websocket.Conn {
		c, _, err := websocket.DefaultDialer.DialContext(ctx, "ws"+strings.TrimPrefix(server.URL, "http")+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Close() })
		return c
	}
	_ = connect("/a")
	select {
	case <-barrier.entered:
	case <-ctx.Done():
		t.Fatal("older registration did not reach barrier")
	}
	connB := connect("/b")
	_ = connB.SetReadDeadline(time.Now().Add(2 * time.Second))
	var welcome map[string]any
	if err := connB.ReadJSON(&welcome); err != nil {
		t.Fatal(err)
	}
	select {
	case <-phases[b.SessionID]:
	case <-ctx.Done():
		t.Fatal("newer local installation did not finish")
	}
	barrier.unblock()
	select {
	case <-phases[a.SessionID]:
	case <-ctx.Done():
		t.Fatal("older registration did not finish")
	}
	current, err := registry.Lookup(ctx, id)
	if err != nil || current == nil || *current != b {
		t.Fatalf("newer route replaced: %+v/%v", current, err)
	}
	if got := rc.GetRaw().Get(ctx, "driver:location_session:"+id.String()).Val(); got != b.InstanceID.String()+":"+b.SessionID.String() {
		t.Fatalf("socket/location owners torn: %s", got)
	}
	if scenario == "late_local_installation" {
		hubB.mu.RLock()
		currentClient := hubB.clients[id]
		hubB.mu.RUnlock()
		if currentClient == nil || currentClient.session != b {
			t.Fatal("older local installation displaced the newer connection")
		}
	}
}
