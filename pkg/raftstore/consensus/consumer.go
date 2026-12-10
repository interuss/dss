package consensus

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	dsserr "github.com/interuss/dss/pkg/errors"
	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/raftstore/consensus/membership"
	"github.com/interuss/dss/pkg/raftstore/consensus/node"
	"github.com/interuss/dss/pkg/raftstore/consensus/proposal"
	"github.com/interuss/dss/pkg/raftstore/consensus/storage"
	"github.com/interuss/dss/pkg/raftstore/transport"
	"github.com/interuss/stacktrace"
	"go.etcd.io/raft/v3"
	"go.etcd.io/raft/v3/raftpb"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
)

// errSelfRemoved is returned by consumer.applyConfigChangeV2 when this node applies its own removal from the group.
var errSelfRemoved = stacktrace.NewError("this node was removed from the Raft group")

// confChangeContext is used as the raftpb.ConfChangeV2.Context.
// It carries the information needed to apply the config change.
type confChangeContext struct {
	// ID is used to track the proposal until it is applied.
	ID string
	membership.Member
}

// consumer drives the Raft Ready loop and applies committed entries and snapshots
// to local storage, membership, and the application state machine.
type consumer struct {
	logger *zap.Logger
	nodeID uint64
	node   *node.NodeState

	tickInterval     time.Duration
	snapshotInterval uint64

	storage        *storage.Storage
	transport      *transport.Transport
	membership     *membership.Membership
	tracker        *proposal.WriteTracker
	readTracker    *proposal.ReadTracker
	leader         *leaderRoutines
	metrics        *metrics
	getAppSnapshot func() (*proposalpb.Snapshot, error)
	commitC        chan<- proposal.EntryCommit

	readyOnce sync.Once
	readyC    chan struct{} // closed once this node is a member of the group and knows its leader
	stopC     chan struct{} // when closed, signals shutdown to the raft updates consumer goroutine
	doneC     chan struct{} // closed when the raft updates consumer exits
	failedC   chan *failure // receives why the consumer exits, unless stopC stopped it

	confState     *raftpb.ConfState
	leaderID      uint64
	snapshotIndex *atomic.Uint64
	appliedIndex  uint64
}

func newConsumer(
	logger *zap.Logger,
	nodeID uint64,
	node *node.NodeState,
	tickInterval time.Duration,
	snapshotInterval uint64,
	storage *storage.Storage,
	snapshotIndex *atomic.Uint64,
	transport *transport.Transport,
	membership *membership.Membership,
	tracker *proposal.WriteTracker,
	readTracker *proposal.ReadTracker,
	leader *leaderRoutines,
	metrics *metrics,
	getAppSnapshot func() (*proposalpb.Snapshot, error),
	commitC chan<- proposal.EntryCommit,
) (*consumer, error) {
	c := &consumer{
		logger:           logger,
		nodeID:           nodeID,
		node:             node,
		tickInterval:     tickInterval,
		snapshotInterval: snapshotInterval,
		storage:          storage,
		snapshotIndex:    snapshotIndex,
		transport:        transport,
		membership:       membership,
		tracker:          tracker,
		readTracker:      readTracker,
		leader:           leader,
		metrics:          metrics,
		getAppSnapshot:   getAppSnapshot,
		commitC:          commitC,
		readyC:           make(chan struct{}),
		stopC:            make(chan struct{}),
		doneC:            make(chan struct{}),
		failedC:          make(chan *failure, 1),
	}

	snap, err := storage.Snapshot()
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to get snapshot from storage")
	}

	if len(snap.Data) > 0 {
		initSnapshot, err := decodeSnapshot(snap.Data)
		if err != nil {
			return nil, stacktrace.Propagate(err, "failed to decode snapshot")
		}
		err = membership.Restore(initSnapshot.Members, initSnapshot.Removed)
		if err != nil {
			return nil, stacktrace.Propagate(err, "failed to restore membership")
		}
		commitC <- proposal.EntryCommit{Snapshot: initSnapshot.AppSnapshot}
	} else {
		// there is no snapshot to load, so we empty the state. Otherwise a group that is started again in this
		// process would apply its WAL on top of the state it left.
		done := make(chan proposal.Result, 1)
		commitC <- proposal.EntryCommit{Reset: true, Done: done}
		<-done
	}

	c.confState = snap.GetMetadata().GetConfState()
	c.snapshotIndex.Store(snap.GetMetadata().GetIndex())
	c.appliedIndex = snap.GetMetadata().GetIndex()

	return c, nil
}

func (c *consumer) entriesToApply(entries []*raftpb.Entry) ([]*raftpb.Entry, error) {
	if len(entries) == 0 {
		return entries, nil
	}

	result := make([]*raftpb.Entry, 0)

	firstIdx := entries[0].GetIndex()
	if firstIdx > c.appliedIndex+1 {
		return nil, stacktrace.NewError("unexpected gap: first committed entry index %d > applied index %d + 1", firstIdx, c.appliedIndex)
	}

	// Skip entries that have already been applied.
	if skip := c.appliedIndex + 1 - firstIdx; skip < uint64(len(entries)) {
		result = entries[skip:]
	}

	return result, nil
}

// fail reports why the consumer exits. The group is then stopped and started again by Consensus.restartOnFailure.
func (c *consumer) fail(kind failureKind, err error) {
	c.logger.Error("raft group failed", zap.String("kind", string(kind)), zap.Error(err))
	c.failedC <- &failure{kind: kind, err: err}
}

// startRaftUpdatesConsumer starts a goroutine that processes the Ready channel of the Raft node and applies committed entries to the state machine.
// It exits on the first error, see fail.
func (c *consumer) startRaftUpdatesConsumer() {
	raftNode := c.node.RaftNode()
	go func() {
		defer close(c.doneC)
		defer c.leader.set(false)

		ticker := time.NewTicker(c.tickInterval)
		defer ticker.Stop()

		for {
			select {
			case <-c.stopC:
				return
			case <-ticker.C:
				raftNode.Tick()
			case err := <-c.storage.PurgeErrC():
				c.fail(kindStorage, stacktrace.Propagate(err, "failed to purge old WAL segments and snapshots"))
				return
			case raftUpdate, ok := <-raftNode.Ready():
				if !ok {
					c.fail(kindCorrupt, stacktrace.NewError("could not read from Ready()"))
					return
				}

				if softState := raftUpdate.SoftState; softState != nil {
					c.leaderID = softState.Lead
					c.leader.set(softState.RaftState == raft.StateLeader)
				}

				err := c.storage.HandleReceivedState(raftUpdate.Snapshot, raftUpdate.HardState, raftUpdate.Entries)
				if err != nil {
					c.fail(kindStorage, stacktrace.Propagate(err, "failed to handle received snapshot"))
					return
				}

				if !raft.IsEmptySnap(raftUpdate.Snapshot) {
					index := raftUpdate.Snapshot.GetMetadata().GetIndex()
					if index <= c.appliedIndex {
						c.fail(kindCorrupt, stacktrace.NewError("snapshot index %d shall be greater than current applied index %d", index, c.appliedIndex))
						return
					}

					env, err := decodeSnapshot(raftUpdate.Snapshot.GetData())
					if err != nil {
						c.fail(kindCorrupt, stacktrace.Propagate(err, "failed to decode received snapshot"))
						return
					}

					err = c.membership.Restore(env.Members, env.Removed)
					if err != nil {
						c.fail(kindCorrupt, stacktrace.Propagate(err, "failed to restore membership"))
						return
					}
					c.commitC <- proposal.EntryCommit{Snapshot: env.AppSnapshot}

					c.confState = raftUpdate.Snapshot.GetMetadata().GetConfState()
					c.snapshotIndex.Store(raftUpdate.Snapshot.GetMetadata().GetIndex())
					c.appliedIndex = raftUpdate.Snapshot.GetMetadata().GetIndex()
				}

				c.updateSnapshotConfState(raftUpdate.Messages)
				c.transport.Send(raftUpdate.Messages)

				entries, err := c.entriesToApply(raftUpdate.CommittedEntries)
				if err != nil {
					c.fail(kindCorrupt, stacktrace.Propagate(err, "failed to get entries to apply"))
					return
				}

				err = c.publishEntries(entries)
				if errors.Is(err, errSelfRemoved) {
					c.node.SetRemoved()
					c.fail(kindRemoved, err)
					return
				}
				if err != nil {
					c.fail(kindOf(err, kindCorrupt), stacktrace.Propagate(err, "failed to publish entries"))
					return
				}

				for _, rs := range raftUpdate.ReadStates {
					c.readTracker.SetIndex(string(rs.RequestCtx), rs.Index, c.appliedIndex)
				}
				// A read's ReadState may have arrived in an earlier Ready() batch than the
				// entries it depends on, so re-check pending reads on every apply too.
				c.readTracker.ReleaseUpTo(c.appliedIndex)

				raftNode.Advance()

				if c.leaderID != raft.None && c.membership.IsMember(c.nodeID) {
					c.readyOnce.Do(func() {
						c.logger.Info("ready to serve requests", zap.Uint64("leaderID", c.leaderID))
						close(c.readyC)
					})
				}
			case err := <-c.transport.ErrorC():
				// rafthttp reports critical errors here (e.g. this node was removed) and asks to stop the raft node and transport
				c.fail(kindTransport, err)
				return
			}
		}
	}()
}

func (c *consumer) publishEntries(entries []*raftpb.Entry) error {
	if len(entries) == 0 {
		return nil
	}

	c.logger.Debug("publishing entries", zap.Int("numEntries", len(entries)), zap.Uint64("firstIndex", entries[0].GetIndex()), zap.Uint64("lastIndex", entries[len(entries)-1].GetIndex()))

	var wg sync.WaitGroup
	for _, entry := range entries {
		switch entry.GetType() {
		case raftpb.EntryNormal:
			if err := c.submitNormalEntryToStorage(entry.GetData(), &wg); err != nil {
				return stacktrace.Propagate(err, "failed to process normal entry")
			}
		case raftpb.EntryConfChange:
			if err := c.applyConfigChange(entry.GetData()); err != nil {
				return stacktrace.Propagate(err, "failed to process config change entry")
			}
		case raftpb.EntryConfChangeV2:
			if err := c.applyConfigChangeV2(entry.GetData()); err != nil {
				return stacktrace.Propagate(err, "failed to process config change v2 entry")
			}
		}
	}

	// Wait for all entries to be applied before updating the applied index and potentially triggering a snapshot.
	wg.Wait()
	c.appliedIndex = entries[len(entries)-1].GetIndex()
	if c.appliedIndex-c.snapshotIndex.Load() < c.snapshotInterval {
		return nil
	}

	start := time.Now()
	members, removed := c.membership.Clone()
	data, err := encodeSnapshot(members, removed, c.getAppSnapshot)
	if err != nil {
		return stacktrace.Propagate(err, "failed to encode snapshot")
	}

	if err := c.storage.TriggerSnapshot(c.appliedIndex, c.confState, data); err != nil {
		return &failure{kind: kindStorage, err: stacktrace.Propagate(err, "failed to trigger snapshot")}
	}

	c.metrics.recordSnapshot(context.Background(), start)
	c.snapshotIndex.Store(c.appliedIndex)
	return nil
}

// submitNormalEntryToStorage passes the proposal to the store and waits for the result to be returned before untracking it.
func (c *consumer) submitNormalEntryToStorage(data []byte, wg *sync.WaitGroup) error {
	if len(data) == 0 {
		return nil
	}

	prop, err := proposal.Decode(data)
	if err != nil {
		return stacktrace.Propagate(err, "failed to decode committed proposal")
	}

	applyDoneC := make(chan proposal.Result, 1)
	wg.Go(func() {
		// Ensure that the tracker is cleaned up.
		c.tracker.Untrack(prop.ID, <-applyDoneC)
	})

	c.commitC <- proposal.EntryCommit{Prop: prop, Done: applyDoneC}
	return nil
}

// raftpb.ConfChange is still used internally by Raft to bootstrap the group; we apply the change to the node
// and record the URL of the bootstrap members. Changes requested by clients are processed by applyConfigChangeV2.
func (c *consumer) applyConfigChange(data []byte) error {
	cc := &raftpb.ConfChange{}
	if err := proto.Unmarshal(data, cc); err != nil {
		return stacktrace.Propagate(err, "failed to unmarshal config change data")
	}

	c.confState = c.node.RaftNode().ApplyConfChange(cc)

	if cc.GetType() == raftpb.ConfChangeAddNode {
		var m proposalpb.Member
		if err := proto.Unmarshal(cc.GetContext(), &m); err != nil {
			return stacktrace.Propagate(err, "failed to unmarshal context of config change adding node %d", cc.GetNodeId())
		}
		c.membership.AddNode(cc.GetNodeId(), membership.Member{URL: m.GetPeerUrl()})
	}
	return nil
}

// applyConfigChangeV2 applies a committed membership change requested by a client.
// Invalid changes are rejected and leave the configuration unchanged.
// It returns errSelfRemoved if this node was removed from the group.
func (c *consumer) applyConfigChangeV2(data []byte) error {
	cc := &raftpb.ConfChangeV2{}
	err := proto.Unmarshal(data, cc)
	if err != nil {
		return stacktrace.Propagate(err, "failed to unmarshal config change data")
	}

	var cctx confChangeContext
	if len(cc.GetContext()) > 0 {
		var pbCtx proposalpb.ConfChangeContext
		if err := proto.Unmarshal(cc.GetContext(), &pbCtx); err != nil {
			return stacktrace.Propagate(err, "failed to unmarshal config change context")
		}
		cctx = confChangeContext{ID: pbCtx.GetId(), URL: pbCtx.GetMember().GetPeerUrl()}
	}

	if len(cc.GetChanges()) != 1 {
		err = stacktrace.NewErrorWithCode(dsserr.BadRequest, "expected exactly one change, got %d", len(cc.GetChanges()))
	} else {
		err = c.membership.ValidateConfChange(cc.GetChanges()[0], cctx.Member)
	}
	if err != nil {
		c.logger.Warn("rejecting config change", zap.String("id", cctx.ID), zap.Error(err))
		// A rejected change is treated as a no-op.
		c.tracker.Untrack(cctx.ID, proposal.Result{Error: err})
		return nil
	}

	change := cc.GetChanges()[0]
	c.confState = c.node.RaftNode().ApplyConfChange(cc)

	selfRemoved := false
	switch change.GetType() {
	case raftpb.ConfChangeAddNode:
		c.membership.AddNode(change.GetNodeId(), cctx.Member)

	case raftpb.ConfChangeRemoveNode:
		c.membership.RemoveNode(change.GetNodeId())
		selfRemoved = change.GetNodeId() == c.nodeID
	}

	c.logger.Info("applied config change", zap.String("id", cctx.ID), zap.Stringer("type", change.GetType()), zap.Uint64("nodeID", change.GetNodeId()))
	c.tracker.Untrack(cctx.ID, proposal.Result{})

	if selfRemoved {
		return errSelfRemoved
	}
	return nil
}

// updateSnapshotConfState replaces the ConfState of the snapshots sent to followers with the current one.
func (c *consumer) updateSnapshotConfState(msgs []*raftpb.Message) {
	for i := range msgs {
		if msgs[i].GetType() == raftpb.MsgSnap {
			msgs[i].Snapshot.Metadata.ConfState = c.confState
		}
	}
}
