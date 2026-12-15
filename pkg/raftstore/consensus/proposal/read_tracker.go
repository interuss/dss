package proposal

import "sync"

// pendingRead tracks a ReadIndex request
// once the matching raft.ReadState arrives, index holds the commit index the caller must wait
// for its own appliedIndex to reach before it is safe to read local state.
type pendingRead struct {
	index      uint64
	indexKnown bool
	done       chan struct{}
}

// ReadTracker keeps track of pending ReadIndex requests
type ReadTracker struct {
	mu      sync.RWMutex
	pending map[string]*pendingRead
}

func NewReadTracker() *ReadTracker {
	return &ReadTracker{
		pending: make(map[string]*pendingRead),
	}
}

// Track registers a pending read and returns a channel that closes once it is safe to read local state
func (r *ReadTracker) Track(id string) <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()

	p := &pendingRead{done: make(chan struct{})}
	r.pending[id] = p
	return p.done
}

// SetIndex records the commit index a ReadState reported for id, and
// immediately releases the waiter if appliedIndex already satisfies it.
func (r *ReadTracker) SetIndex(id string, index uint64, appliedIndex uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()

	p, ok := r.pending[id]
	if !ok {
		return
	}

	p.index = index
	p.indexKnown = true

	if index <= appliedIndex {
		close(p.done)
		delete(r.pending, id)
	}
}

// ReleaseUpTo signals and removes every pending read whose recorded index is now satisfied by appliedIndex.
// Must be called after every appliedIndex advance, since a read's ReadState may have arrived before the entries it depends on were applied.
func (r *ReadTracker) ReleaseUpTo(appliedIndex uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for id, p := range r.pending {
		if p.indexKnown && p.index <= appliedIndex {
			close(p.done)
			delete(r.pending, id)
		}
	}
}

// Untrack removes a pending read without signaling it
// e.g. when the caller's context is done before a matching ReadState ever arrived.
func (r *ReadTracker) Untrack(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	delete(r.pending, id)
}

func (r *ReadTracker) PendingCount() int {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return len(r.pending)
}
