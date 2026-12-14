package driver

import (
	"context"
	"database/sql"
	"errors"
	"testing"

	domain "github.com/ashadashraf/ride-hail-app/internal/domain/driver"
	"github.com/ashadashraf/ride-hail-app/internal/domain/outbox"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type offlineRepository struct {
	ports.DriverRepository
	driver    *domain.Driver
	active    bool
	lookupErr error
	saved     bool
}

func (r *offlineRepository) GetByIDTx(context.Context, *sql.Tx, uuid.UUID) (*domain.Driver, error) {
	return r.driver, nil
}
func (r *offlineRepository) HasActiveAssignmentTx(context.Context, *sql.Tx, uuid.UUID) (bool, error) {
	return r.active, r.lookupErr
}
func (r *offlineRepository) SaveTx(context.Context, *sql.Tx, *domain.Driver) error {
	r.saved = true
	return nil
}

type offlineTransaction struct{}

func (offlineTransaction) WithinTx(_ context.Context, fn func(*sql.Tx) error) error { return fn(nil) }

type offlineOutbox struct {
	ports.OutboxRepository
	inserted bool
}

func (r *offlineOutbox) Insert(context.Context, *sql.Tx, *outbox.Event) error {
	r.inserted = true
	return nil
}

func TestOfflinePreservesActiveAssignmentAndFailsClosed(t *testing.T) {
	dependencyErr := errors.New("assignment lookup unavailable")
	for _, tc := range []struct {
		name                 string
		active               bool
		lookupErr, errorWant error
		write                bool
	}{
		{"active passenger", true, nil, ports.ErrDriverUnavailable, false},
		{"unavailable assignment evidence", false, dependencyErr, dependencyErr, false},
		{"idle driver", false, nil, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := &domain.Driver{ID: uuid.New(), Status: domain.StatusBusy}
			if tc.write {
				d.Status = domain.StatusOnline
			}
			before := d.Status
			repo := &offlineRepository{driver: d, active: tc.active, lookupErr: tc.lookupErr}
			events := &offlineOutbox{}
			service := NewDriverService(repo, offlineTransaction{}, events, nil)
			err := service.GoOffline(context.Background(), d.ID, "driver requested")
			if !errors.Is(err, tc.errorWant) {
				t.Fatalf("GoOffline error=%v want=%v", err, tc.errorWant)
			}
			if repo.saved != tc.write || events.inserted != tc.write {
				t.Fatal("unauthorized offline state/event write")
			}
			if !tc.write && d.Status != before {
				t.Fatal("active trip status mutated")
			}
		})
	}
}
