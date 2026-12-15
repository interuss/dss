package consensus

import (
	"context"
	"sync"
	"time"

	"github.com/interuss/dss/pkg/raftstore/consensus/node"
	"go.etcd.io/raft/v3"
	"go.uber.org/zap"
)

// leaderRoutines runs routines while this node is the leader of the group.
type leaderRoutines struct {
	sync.Mutex
	routines []leaderRoutine
	cancel   context.CancelFunc // cancels the running routines, nil while this node is not the leader
}

type leaderRoutine struct {
	ctx context.Context // parent context of each run of fn
	fn  func(ctx context.Context)
}

// add registers fn and starts it if this node is the leader.
func (l *leaderRoutines) add(ctx context.Context, fn func(ctx context.Context)) {
	l.Lock()
	defer l.Unlock()
	r := leaderRoutine{ctx: ctx, fn: fn}
	l.routines = append(l.routines, r)
	if l.cancel != nil {
		l.start(r)
	}
}

// set starts the routines when this node becomes the leader and cancels them when it stops being one.
func (l *leaderRoutines) set(leader bool) {
	l.Lock()
	defer l.Unlock()
	if leader == (l.cancel != nil) {
		return
	}
	if !leader {
		l.cancel()
		l.cancel = nil
		return
	}
	l.cancel = func() {}
	for _, r := range l.routines {
		l.start(r)
	}
}

func (l *leaderRoutines) start(r leaderRoutine) {
	ctx, cancel := context.WithCancel(r.ctx)
	cancelOthers := l.cancel
	l.cancel = func() { cancelOthers(); cancel() }
	go r.fn(ctx)
}

// leaderTracker signals every change of the known leader of the group.
type leaderTracker struct {
	sync.Mutex
	lead    uint64
	changeC chan struct{} // closed and replaced every time a new leader is known
}

func newLeaderTracker() *leaderTracker {
	return &leaderTracker{changeC: make(chan struct{})}
}

// changed returns a channel closed when a new leader is known.
func (l *leaderTracker) changed() <-chan struct{} {
	l.Lock()
	defer l.Unlock()
	return l.changeC
}

// set records lead as the known leader, raft.None if there is none.
func (l *leaderTracker) set(lead uint64) {
	l.Lock()
	defer l.Unlock()
	if lead != raft.None && lead != l.lead {
		close(l.changeC)
		l.changeC = make(chan struct{})
	}
	l.lead = lead
}

// transferLeadership hands the leadership over to the most up-to-date active voter if this node is the leader.
func (c *Consensus) transferLeadership(ctx context.Context) {
	raftNode, state := c.node.Get()
	if state != node.Member {
		return
	}
	status := raftNode.Status()
	if status.RaftState != raft.StateLeader {
		return
	}
	var transferee, match uint64
	for id, pr := range status.Progress {
		if id != c.nodeID && !pr.IsLearner && pr.RecentActive && pr.Match >= match {
			transferee, match = id, pr.Match
		}
	}
	if transferee == raft.None {
		c.logger.Warn("no active voter to transfer the leadership to before stopping")
		return
	}
	c.logger.Info("transferring leadership before stopping", zap.Uint64("transferee", transferee))
	transferCtx, cancel := context.WithTimeout(ctx, 2*time.Duration(c.config.ElectionTick)*c.tickInterval)
	defer cancel()
	raftNode.TransferLeadership(transferCtx, c.nodeID, transferee)
	for transferCtx.Err() == nil {
		st := raftNode.Status()
		// no transfer pending and a leader is known
		if (st.RaftState != raft.StateLeader || st.LeadTransferee == raft.None) && st.Lead != raft.None {
			break
		}
		time.Sleep(c.tickInterval)
	}
	if lead := raftNode.Status().Lead; lead == transferee {
		c.logger.Info("leadership transferred", zap.Uint64("leader", lead))
	} else {
		c.logger.Warn("leadership transfer failed", zap.Uint64("transferee", transferee), zap.Uint64("leader", lead))
	}
}
