package realtime

import (
	"context"
	"strconv"
	"time"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

const maxTrackedRecoveryOffers = 32

type offerIdentity struct {
	rideID     uuid.UUID
	generation int
}

type offerRecoveryState struct {
	expiresAt time.Time
	next      time.Time
	attempts  int
	acked     bool
}

// Recovery state is connection-local, generation-specific and capped. A fresh
// connection deliberately starts fresh: an ACK on a dead socket is not receipt
// by the replacement session. In-flight transport can still race an ACK.
func (c *Client) claimRecovery(offer ports.EligibleOffer, ack bool) bool {
	c.recoveryMu.Lock()
	defer c.recoveryMu.Unlock()
	now := time.Now()
	for key, state := range c.recovery {
		if !state.expiresAt.After(now) {
			delete(c.recovery, key)
		}
	}
	key := offerIdentity{offer.RideID, offer.Generation}
	state, exists := c.recovery[key]
	if !exists && len(c.recovery) >= maxTrackedRecoveryOffers {
		return false
	}
	if c.recovery == nil {
		c.recovery = make(map[offerIdentity]offerRecoveryState)
	}
	state.expiresAt = offer.ExpiresAt
	if ack {
		state.acked = true
		c.recovery[key] = state
		return false
	}
	if state.acked || state.attempts >= 3 || now.Before(state.next) || !offer.ExpiresAt.After(now) {
		return false
	}
	state.attempts++
	state.next = now.Add(2 * time.Second)
	c.recovery[key] = state
	return true
}

func (c *Client) acknowledgeOffer(offer ports.EligibleOffer) { c.claimRecovery(offer, true) }

// writeOffer returns false only when the connection/session cannot be reused.
// The queued caller's deadline bounds both validation and socket I/O; a caller
// returning on timeout must not leave unbounded database work in this writer.
func (c *Client) writeOffer(parent context.Context, write offerWrite) (keepOpen bool) {
	written := false
	defer func() { write.result <- written }()
	ctx, cancel := context.WithTimeout(write.ctx, writeWait)
	defer cancel()
	stop := context.AfterFunc(parent, cancel)
	defer stop()
	observability.WebSocketOfferQueueDurationSeconds.Observe(time.Since(write.enqueued).Seconds())
	if ctx.Err() != nil {
		return true
	}
	current, err := c.registry.Refresh(ctx, c.driverID, c.session)
	if err != nil || !current {
		return ctx.Err() != nil
	}
	offer, err := c.offers.GetEligible(ctx, write.offer.RideID, c.driverID)
	if err != nil || offer == nil || offer.Generation != write.offer.Generation || ctx.Err() != nil {
		return true
	}
	deadline, _ := ctx.Deadline()
	_ = c.conn.SetWriteDeadline(deadline)
	msg := OutgoingMessage{Type: "ride.offer.received", Data: map[string]string{
		"ride_id": offer.RideID.String(), "driver_id": c.driverID.String(),
		"matching_generation": strconv.Itoa(offer.Generation),
		"expires_at":          offer.ExpiresAt.UTC().Format(time.RFC3339Nano), "ack_required": "true",
	}}
	started := time.Now()
	err = c.conn.WriteJSON(msg)
	observability.WebSocketOfferWriteDurationSeconds.Observe(time.Since(started).Seconds())
	written = err == nil
	return written
}
