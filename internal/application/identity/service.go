// Package identity orchestrates verified external identities and internal accounts.
package identity

import (
	"context"
	"crypto/sha256"
	"errors"
	"sync"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"golang.org/x/sync/singleflight"
)

const maxEvidence = 10000

type evidence struct {
	until     time.Time
	principal ports.Principal
	denied    bool
}
type Service struct {
	bootstrapLimiter ports.AbuseLimiter
	telemetry        ports.IdentityTelemetry
	verifier         ports.IdentityVerifier
	repository       ports.IdentityRepository
	mu               sync.Mutex
	provider         map[[32]byte]evidence
	accounts         map[string]evidence
	refresh          chan struct{}
	group            singleflight.Group
	now              func() time.Time
}

func (s *Service) SetTelemetry(t ports.IdentityTelemetry)   { s.telemetry = t }
func (s *Service) SetBootstrapLimiter(l ports.AbuseLimiter) { s.bootstrapLimiter = l }
func (s *Service) observe(stage, outcome string, started time.Time) {
	if s.telemetry != nil {
		s.telemetry.ObserveIdentity(stage, outcome, time.Since(started))
	}
}
func NewService(v ports.IdentityVerifier, r ports.IdentityRepository) *Service {
	return &Service{verifier: v, repository: r, provider: make(map[[32]byte]evidence), accounts: make(map[string]evidence), refresh: make(chan struct{}, 32), now: time.Now}
}
func (s *Service) verify(ctx context.Context, raw string, fresh bool) (ports.VerifiedIdentity, error) {
	if len(raw) == 0 || len(raw) > 8192 {
		return ports.VerifiedIdentity{}, ports.ErrUnauthenticated
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	select {
	case s.refresh <- struct{}{}:
		defer func() { <-s.refresh }()
	case <-ctx.Done():
		return ports.VerifiedIdentity{}, ports.ErrIdentityUnavailable
	}
	started := time.Now()
	id, err := s.verifier.Verify(ctx, raw)
	outcome := "ok"
	if err != nil {
		outcome = "error"
	}
	s.observe("local_verification", outcome, started)
	if err != nil {
		return id, err
	}
	now := s.now()
	if id.Subject == "" || id.Issuer == "" || !id.ExpiresAt.After(now) {
		return id, ports.ErrUnauthenticated
	}
	// Provider revocation is scoped to UID/auth_time, not each refreshed ID token.
	// Every credential is still locally verified before sharing this evidence.
	digest := sha256.Sum256([]byte(id.Issuer + "\x00" + id.Subject + "\x00" + id.AuthenticatedAt.UTC().Format(time.RFC3339Nano)))
	s.mu.Lock()
	e, ok := s.provider[digest]
	s.mu.Unlock()
	if ok && e.denied && e.until.After(now) {
		return id, ports.ErrUnauthenticated
	}
	if !fresh && ok && e.until.After(now) {
		s.observe("provider_cache", "hit", time.Now())
		return id, nil
	}
	s.observe("provider_cache", "miss", time.Now())
	// Bound concurrent remote lookups and waiting callers through the request deadline.
	groupKey := string(digest[:])
	if fresh {
		groupKey += "fresh"
	}
	_, err, _ = s.group.Do(groupKey, func() (any, error) {
		if !fresh {
			s.mu.Lock()
			cached, found := s.provider[digest]
			s.mu.Unlock()
			if found && cached.until.After(s.now()) {
				if cached.denied {
					return nil, ports.ErrUnauthenticated
				}
				return nil, nil
			}
		}
		started := s.now()
		remoteStarted := time.Now()
		current, err := s.verifier.VerifyCurrent(ctx, raw)
		outcome := "ok"
		if err != nil {
			outcome = "error"
		}
		s.observe("provider_revocation", outcome, remoteStarted)
		if err != nil {
			s.mu.Lock()
			previous, exists := s.provider[digest]
			if !exists || !previous.denied || !previous.until.After(s.now()) {
				delete(s.provider, digest)
			}
			if errors.Is(err, ports.ErrUnauthenticated) {
				if len(s.provider) >= maxEvidence {
					clear(s.provider)
				}
				s.provider[digest] = evidence{until: id.ExpiresAt, denied: true}
			}
			s.mu.Unlock()
			return nil, err
		}
		if current.Subject != id.Subject || current.Issuer != id.Issuer {
			return nil, ports.ErrUnauthenticated
		}
		until := started.Add(45 * time.Second)
		if id.ExpiresAt.Before(until) {
			until = id.ExpiresAt
		}
		s.mu.Lock()
		previous, exists := s.provider[digest]
		if exists && previous.denied && previous.until.After(s.now()) {
			s.mu.Unlock()
			return nil, ports.ErrUnauthenticated
		}
		if len(s.provider) >= maxEvidence {
			clear(s.provider)
		}
		s.provider[digest] = evidence{until: until}
		s.mu.Unlock()
		return nil, nil
	})
	return id, err
}
func (s *Service) Authenticate(ctx context.Context, raw string, fresh, gps bool) (ports.Principal, error) {
	id, err := s.verify(ctx, raw, fresh)
	if err != nil {
		return ports.Principal{}, err
	}
	key := id.Issuer + "\x00" + id.Subject
	now := s.now()
	s.mu.Lock()
	cached, ok := s.accounts[key]
	s.mu.Unlock()
	if gps && !fresh && ok && cached.until.After(now) {
		s.observe("account_cache", "hit", time.Now())
		p := cached.principal
		p.ExpiresAt = id.ExpiresAt
		return p, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	lookupStarted := time.Now()
	p, err := s.repository.Resolve(ctx, id)
	outcome := "ok"
	if err != nil {
		outcome = "error"
	}
	s.observe("account_resolution", outcome, lookupStarted)
	if err != nil {
		s.mu.Lock()
		delete(s.accounts, key)
		s.mu.Unlock()
		return p, err
	}
	p.ExpiresAt = id.ExpiresAt
	if gps {
		s.mu.Lock()
		if len(s.accounts) >= maxEvidence {
			clear(s.accounts)
		}
		previous, exists := s.accounts[key]
		if !exists || previous.principal.Revision <= p.Revision {
			s.accounts[key] = evidence{until: now.Add(15 * time.Second), principal: p}
		}
		s.mu.Unlock()
	}
	return p, nil
}
func (s *Service) Bootstrap(ctx context.Context, raw string) (ports.Principal, error) {
	id, err := s.verify(ctx, raw, false)
	if err != nil {
		return ports.Principal{}, err
	}
	if s.bootstrapLimiter != nil {
		ok, err := s.bootstrapLimiter.Allow(ctx, "bootstrap-identity:"+id.Issuer+":"+id.Subject, 10, time.Minute)
		if err != nil {
			return ports.Principal{}, ports.ErrIdentityUnavailable
		}
		if !ok {
			return ports.Principal{}, ports.ErrRateLimited
		}
	}
	id, err = s.verify(ctx, raw, true)
	if err != nil {
		return ports.Principal{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	p, err := s.repository.Bootstrap(ctx, id)
	p.ExpiresAt = id.ExpiresAt
	return p, err
}

// VerifyFresh runs after the authenticated operation's distributed abuse quota.
func (s *Service) VerifyFresh(ctx context.Context, raw string) error {
	_, err := s.verify(ctx, raw, true)
	return err
}
