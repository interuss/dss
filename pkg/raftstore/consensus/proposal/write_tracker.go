package proposal

import "sync"

// WriteTracker keeps track of pending write proposals until their result is known.
type WriteTracker struct {
	mu      sync.RWMutex
	pending map[string]chan Result
}

func NewWriteTracker() *WriteTracker {
	return &WriteTracker{
		pending: make(map[string]chan Result),
	}
}

func (p *WriteTracker) Track(id string) chan Result {
	p.mu.Lock()
	defer p.mu.Unlock()

	applied := make(chan Result, 1)
	p.pending[id] = applied
	return applied
}

func (p *WriteTracker) Untrack(id string, result Result) {
	p.mu.Lock()
	defer p.mu.Unlock()

	applied, ok := p.pending[id]
	if !ok {
		return
	}

	applied <- result
	delete(p.pending, id)
}

func (p *WriteTracker) PendingCount() int {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return len(p.pending)
}
