package realtime

import (
	"context"
	"sync"

	"github.com/ashadashraf/ride-hail-app/internal/infrastructure/observability"
	"github.com/ashadashraf/ride-hail-app/internal/ports"
	"github.com/google/uuid"
)

type Hub struct {
	mu      sync.RWMutex
	clients map[uuid.UUID]*Client
}

func NewHub() *Hub {
	return &Hub{
		clients: make(map[uuid.UUID]*Client),
	}
}

func (h *Hub) Register(driverID uuid.UUID, c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if old, ok := h.clients[driverID]; ok {
		old.Close()
	}

	h.clients[driverID] = c
	observability.RealtimeWebSocketConnections.Set(float64(len(h.clients)))
}

func (h *Hub) Unregister(driverID uuid.UUID, c *Client) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if current, ok := h.clients[driverID]; ok && current == c {
		delete(h.clients, driverID)
		observability.RealtimeWebSocketConnections.Set(float64(len(h.clients)))
	}
}

func (h *Hub) SendOffer(ctx context.Context, driverID, sessionID uuid.UUID, offer ports.EligibleOffer) bool {
	h.mu.RLock()
	client, ok := h.clients[driverID]
	h.mu.RUnlock()

	if !ok || client.session.SessionID != sessionID {
		return false
	}

	return client.SendOffer(ctx, offer)
}

func (h *Hub) ConnectionCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// CloseAll interrupts blocking socket reads during API shutdown. Each client's
// normal read-pump cleanup removes only its own Redis session.
func (h *Hub) CloseAll() {
	h.mu.RLock()
	clients := make([]*Client, 0, len(h.clients))
	for _, client := range h.clients {
		clients = append(clients, client)
	}
	h.mu.RUnlock()
	for _, client := range clients {
		client.Close()
	}
}
