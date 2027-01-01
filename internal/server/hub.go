package server

import "sync"

// hub notifies blocked /v1/wait handlers that something changed in a round.
// Pattern: call watch before querying SQLite, then wait on the returned channel if idle.
type hub struct {
	mu    sync.Mutex
	waits map[string]chan struct{}
}

func newHub() *hub { return &hub{waits: map[string]chan struct{}{}} }

func (h *hub) watch(round string) <-chan struct{} {
	h.mu.Lock()
	defer h.mu.Unlock()
	ch, ok := h.waits[round]
	if !ok {
		ch = make(chan struct{})
		h.waits[round] = ch
	}
	return ch
}

// poke wakes all waiters for round. Call after committing the transaction.
func (h *hub) poke(round string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ch, ok := h.waits[round]; ok {
		close(ch)
		delete(h.waits, round)
	}
}
