package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type verifier struct {
	current  int
	err      error
	authTime time.Time
}

type concurrentVerifier struct {
	calls   atomic.Int64
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (v *concurrentVerifier) Verify(context.Context, string) (ports.VerifiedIdentity, error) {
	return ports.VerifiedIdentity{Issuer: "trusted", Subject: "opaque", ExpiresAt: time.Now().Add(time.Hour)}, nil
}
func (v *concurrentVerifier) VerifyCurrent(c context.Context, s string) (ports.VerifiedIdentity, error) {
	v.calls.Add(1)
	v.once.Do(func() { close(v.started) })
	select {
	case <-v.release:
		return v.Verify(c, s)
	case <-c.Done():
		return ports.VerifiedIdentity{}, ports.ErrIdentityUnavailable
	}
}

type concurrentRepository struct{ p ports.Principal }

func (r concurrentRepository) Resolve(context.Context, ports.VerifiedIdentity) (ports.Principal, error) {
	return r.p, nil
}
func (r concurrentRepository) Bootstrap(c context.Context, id ports.VerifiedIdentity) (ports.Principal, error) {
	return r.Resolve(c, id)
}
func TestConcurrentProviderRefreshIsCoalesced(t *testing.T) {
	v := &concurrentVerifier{started: make(chan struct{}), release: make(chan struct{})}
	p := ports.Principal{AccountID: uuid.New(), RiderID: uuid.New()}
	s := NewService(v, concurrentRepository{p: p})
	var wg sync.WaitGroup
	errs := make(chan error, 64)
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := s.Authenticate(context.Background(), "same-credential", false, true)
			if err == nil && got.AccountID != p.AccountID {
				err = fmt.Errorf("principal changed")
			}
			errs <- err
		}()
	}
	<-v.started
	close(v.release)
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if v.calls.Load() != 1 {
		t.Fatalf("remote refresh amplification: %d", v.calls.Load())
	}
}
func TestRevokedEvidenceCannotReusePositiveCache(t *testing.T) {
	v, r := &verifier{}, &repository{}
	s := NewService(v, r)
	if _, err := s.Authenticate(context.Background(), "credential", false, true); err != nil {
		t.Fatal(err)
	}
	v.err = ports.ErrUnauthenticated
	if _, err := s.Authenticate(context.Background(), "credential", true, false); !errors.Is(err, ports.ErrUnauthenticated) {
		t.Fatal(err)
	}
	v.err = nil
	if _, err := s.Authenticate(context.Background(), "credential", false, true); !errors.Is(err, ports.ErrUnauthenticated) {
		t.Fatal("revoked credential reused positive evidence", err)
	}
}
func TestProviderEvidenceStorageIsBounded(t *testing.T) {
	v, r := cardinalityVerifier{}, &repository{}
	s := NewService(v, r)
	for i := 0; i < maxEvidence+3; i++ {
		if _, err := s.Authenticate(context.Background(), fmt.Sprint(i), false, true); err != nil {
			t.Fatal(err)
		}
	}
	if len(s.provider) > maxEvidence || len(s.accounts) > maxEvidence {
		t.Fatal("unbounded evidence storage")
	}
}

type cardinalityVerifier struct{}

func (v cardinalityVerifier) Verify(_ context.Context, raw string) (ports.VerifiedIdentity, error) {
	return ports.VerifiedIdentity{Issuer: "trusted", Subject: raw, ExpiresAt: time.Now().Add(time.Hour), AuthenticatedAt: time.Unix(1, 0)}, nil
}
func (v cardinalityVerifier) VerifyCurrent(ctx context.Context, raw string) (ports.VerifiedIdentity, error) {
	return v.Verify(ctx, raw)
}

type denyBootstrapLimiter struct{}

func (denyBootstrapLimiter) Allow(context.Context, string, int, time.Duration) (bool, error) {
	return false, nil
}
func TestRefreshedTokensReuseLoginStatusAndBootstrapQuotaPrecedesFreshLookup(t *testing.T) {
	v, r := &verifier{}, &repository{}
	s := NewService(v, r)
	for _, raw := range []string{"old-credential", "refreshed-credential"} {
		if _, err := s.Authenticate(context.Background(), raw, false, true); err != nil {
			t.Fatal(err)
		}
	}
	if v.current != 1 {
		t.Fatal("credential refresh amplified provider status lookups", v.current)
	}
	s.SetBootstrapLimiter(denyBootstrapLimiter{})
	if _, err := s.Bootstrap(context.Background(), "refreshed-credential"); !errors.Is(err, ports.ErrRateLimited) {
		t.Fatal(err)
	}
	if v.current != 1 {
		t.Fatal("quota-denied bootstrap performed fresh provider lookup")
	}
}

func (v *verifier) Verify(context.Context, string) (ports.VerifiedIdentity, error) {
	return ports.VerifiedIdentity{Issuer: "trusted", Subject: "opaque-not-uuid", ExpiresAt: time.Now().Add(time.Hour), AuthenticatedAt: v.authTime}, nil
}
func (v *verifier) VerifyCurrent(c context.Context, s string) (ports.VerifiedIdentity, error) {
	v.current++
	if v.err != nil {
		return ports.VerifiedIdentity{}, v.err
	}
	return v.Verify(c, s)
}

type repository struct {
	calls int
	err   error
}

func (r *repository) Resolve(context.Context, ports.VerifiedIdentity) (ports.Principal, error) {
	r.calls++
	return ports.Principal{AccountID: uuid.New(), RiderID: uuid.New()}, r.err
}
func (r *repository) Bootstrap(c context.Context, i ports.VerifiedIdentity) (ports.Principal, error) {
	return r.Resolve(c, i)
}
func TestBoundedEvidenceAndFreshBusinessResolution(t *testing.T) {
	v, r := &verifier{}, &repository{}
	s := NewService(v, r)
	now := time.Now()
	s.now = func() time.Time { return now }
	for i := 0; i < 3; i++ {
		if _, err := s.Authenticate(context.Background(), "credential", false, true); err != nil {
			t.Fatal(err)
		}
	}
	if v.current != 1 || r.calls != 1 {
		t.Fatalf("GPS repeated dependency calls: %d %d", v.current, r.calls)
	}
	if _, err := s.Authenticate(context.Background(), "credential", false, false); err != nil {
		t.Fatal(err)
	}
	if r.calls != 2 {
		t.Fatal("business operation reused stale account evidence")
	}
	now = now.Add(time.Minute)
	v.err = ports.ErrIdentityUnavailable
	if _, err := s.Authenticate(context.Background(), "credential", false, true); !errors.Is(err, ports.ErrIdentityUnavailable) {
		t.Fatalf("expired evidence extended: %v", err)
	}
}
func TestSuspensionNeverFallsBackToCachedGPS(t *testing.T) {
	v, r := &verifier{}, &repository{}
	s := NewService(v, r)
	if _, err := s.Authenticate(context.Background(), "credential", false, true); err != nil {
		t.Fatal(err)
	}
	r.err = ports.ErrForbidden
	if _, err := s.Authenticate(context.Background(), "credential", true, false); !errors.Is(err, ports.ErrForbidden) {
		t.Fatal(err)
	}
}

// A delayed dependency failure must not erase a newer authoritative denial.
func TestConcurrentProviderFailurePreservesRevocation(t *testing.T) {
	v := &failingConcurrentVerifier{started: make(chan struct{}), release: make(chan struct{})}
	s := NewService(v, concurrentRepository{})
	done := make(chan error, 1)
	go func() { _, err := s.Authenticate(context.Background(), "credential", false, true); done <- err }()
	<-v.started
	id, _ := v.Verify(context.Background(), "")
	digest := sha256.Sum256([]byte(id.Issuer + "\x00" + id.Subject + "\x00" + id.AuthenticatedAt.UTC().Format(time.RFC3339Nano)))
	s.mu.Lock()
	s.provider[digest] = evidence{until: time.Now().Add(time.Hour), denied: true}
	s.mu.Unlock()
	close(v.release)
	if err := <-done; !errors.Is(err, ports.ErrIdentityUnavailable) {
		t.Fatal(err)
	}
	if _, err := s.Authenticate(context.Background(), "credential", false, true); !errors.Is(err, ports.ErrUnauthenticated) {
		t.Fatal("older failure erased revocation", err)
	}
}

type failingConcurrentVerifier struct{ started, release chan struct{} }

func (v *failingConcurrentVerifier) Verify(context.Context, string) (ports.VerifiedIdentity, error) {
	return ports.VerifiedIdentity{Issuer: "trusted", Subject: "opaque", ExpiresAt: time.Now().Add(time.Hour)}, nil
}
func (v *failingConcurrentVerifier) VerifyCurrent(context.Context, string) (ports.VerifiedIdentity, error) {
	close(v.started)
	<-v.release
	return ports.VerifiedIdentity{}, ports.ErrIdentityUnavailable
}
