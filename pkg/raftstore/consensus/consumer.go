package consensus

import (
	"context"
	"errors"
	"maps"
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

// dedupPruneInterval is how much newestProposal must advance between two prunings of the applied proposals.
const dedupPruneInterval = time.Second

// errSelfRemoved is returned by consumer.applyConfigChangeV2 when this node applies its own removal from the group.
var errSelfRemoved = stacktrace.NewError("this node was removed from the Raft group")

// confChangeContext is used as the raftpb.ConfChangeV2.Context.
// It carries the information needed to apply the config change.
type confChangeContext struct {
	// ID is used to track the proposal until it is applied.
	ID string
	// URL is the URL of the node added by the config change.
	URL string
	// AutoPromote is set when the node is added as a learner that promotes itself to voter once it has caught up.
	AutoPromote bool
	// Timestamp is the time of the proposal, used to deduplicate the copies of a retried config change.
	Timestamp time.Time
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
	leaderTracker  *leaderTracker
	metrics        *metrics
	getAppSnapshot func() func() (*proposalpb.Snapshot, error)
	commitC        chan<- proposal.EntryCommit

	readyOnce sync.Once
	readyC    chan struct{} // closed once this node is a member of the group and knows its leader
	stopC     chan struct{} // when closed, signals shutdown to the raft updates consumer goroutine
	doneC     chan struct{} // closed when the raft updates consumer exits

	// appliedProposals maps the ID of the proposals applied within the deduplication window of newestProposal to their timestamp.
	appliedProposals map[string]time.Time
	newestProposal   time.Time
	lastPrune        time.Time
	// dedupFloor is the timestamp before which proposals are refused whatever the deduplication window, so that the
	// proposals pruned with a shorter window are not applied again once it is lengthened.
	dedupFloor time.Time

	// parameters are the parameters of the group, also read by Consensus.Parameters.
	parameters atomic.Pointer[Parameters]

	snapshotDoneC chan error // receives the result of the snapshot in progress, nil if none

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
	leaderTracker *leaderTracker,
	metrics *metrics,
	getAppSnapshot func() func() (*proposalpb.Snapshot, error), //Double function to build prototypes asynchronously.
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
		leaderTracker:    leaderTracker,
		metrics:          metrics,
		getAppSnapshot:   getAppSnapshot,
		commitC:          commitC,
		readyC:           make(chan struct{}),
		stopC:            make(chan struct{}),
		doneC:            make(chan struct{}),
		appliedProposals: map[string]time.Time{},
	}
	c.parameters.Store(&Parameters{DedupWindow: defaultDedupWindow})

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
		c.appliedProposals, c.newestProposal, c.lastPrune = initSnapshot.AppliedProposals, initSnapshot.NewestProposal, initSnapshot.NewestProposal
		c.parameters.Store(&initSnapshot.Parameters)
		c.dedupFloor = initSnapshot.DedupFloor
		commitC <- proposal.EntryCommit{Snapshot: initSnapshot.AppSnapshot}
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

// startRaftUpdatesConsumer starts a goroutine that processes the Ready channel of the Raft node and applies committed entries to the state machine
// TODO: restart the store when this goroutine stops on an error
func (c *consumer) startRaftUpdatesConsumer() {
	raftNode := c.node.RaftNode()
	go func() {
		defer close(c.doneC)
		defer c.leader.set(false)
		defer func() {
			if err := c.waitSnapshot(); err != nil {
				c.logger.Error("failed to snapshot", zap.Error(err))
			}
		}()

		ticker := time.NewTicker(c.tickInterval)
		defer ticker.Stop()

		for {
			select {
			case <-c.stopC:
				return
			case <-ticker.C:
				raftNode.Tick()
			case err := <-c.storage.PurgeErrC():
				c.logger.Error("failed to purge old WAL segments and snapshots", zap.Error(err))
				return
			case err := <-c.snapshotDoneC:
				c.snapshotDoneC = nil
				if err != nil {
					c.logger.Error("failed to snapshot", zap.Error(err))
					return
				}
			case raftUpdate, ok := <-raftNode.Ready():
				if !ok {
					c.logger.Error("could not read from Ready()")
					return
				}

				if softState := raftUpdate.SoftState; softState != nil {
					c.leaderID = softState.Lead
					c.leader.set(softState.RaftState == raft.StateLeader)
					c.leaderTracker.set(softState.Lead)
				}

				if !raft.IsEmptySnap(raftUpdate.Snapshot) {
					if err := c.waitSnapshot(); err != nil {
						c.logger.Error("failed to snapshot", zap.Error(err))
						return
					}
				}

				err := c.storage.HandleReceivedState(raftUpdate.Snapshot, raftUpdate.HardState, raftUpdate.Entries)
				if err != nil {
					c.logger.Error("failed to handle received snapshot", zap.Error(err))
					return
				}

				if !raft.IsEmptySnap(raftUpdate.Snapshot) {
					if err := c.applySnapshot(raftUpdate.Snapshot); err != nil {
						c.logger.Error("failed to apply received snapshot", zap.Error(err))
						return
					}
				}

				c.updateSnapshotConfState(raftUpdate.Messages)
				c.transport.Send(raftUpdate.Messages)

				entries, err := c.entriesToApply(raftUpdate.CommittedEntries)
				if err != nil {
					c.logger.Error("failed to get entries to apply", zap.Error(err))
					return
				}

				err = c.publishEntries(entries)
				if errors.Is(err, errSelfRemoved) {
					c.logger.Warn("this node was removed from the Raft group, stopping")
					c.node.SetRemoved()
					// TODO: let the store do this through Stop, which needs a signal from here
					c.transport.StopPeers()
					raftNode.Stop()
					if err := c.waitSnapshot(); err != nil {
						c.logger.Error("failed to snapshot", zap.Error(err))
					}
					// to start again as a waiting node
					if err := c.storage.Archive(c.nodeID); err != nil {
						c.logger.Error("failed to archive the local state", zap.Error(err))
					}
					return
				}
				if err != nil {
					c.logger.Error("failed to publish entries", zap.Error(err))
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
				c.logger.Error("transport error", zap.Error(err))
				// TODO: same as above
				c.transport.StopPeers()
				raftNode.Stop()
				return
			}
		}
	}()
}

// applySnapshot applies a snapshot received from the leader and releases the local proposals it contains.
func (c *consumer) applySnapshot(snap *raftpb.Snapshot) error {
	if snap.GetMetadata().GetIndex() <= c.appliedIndex {
		return stacktrace.NewError("snapshot index %d shall be greater than current applied index %d", snap.GetMetadata().GetIndex(), c.appliedIndex)
	}

	env, err := decodeSnapshot(snap.GetData())
	if err != nil {
		return stacktrace.Propagate(err, "failed to decode received snapshot")
	}

	err = c.membership.Restore(env.Members, env.Removed)
	if err != nil {
		return stacktrace.Propagate(err, "failed to restore membership")
	}
	c.appliedProposals, c.newestProposal, c.lastPrune = env.AppliedProposals, env.NewestProposal, env.NewestProposal
	c.parameters.Store(&env.Parameters)
	c.dedupFloor = env.DedupFloor
	for id := range env.AppliedProposals {
		c.tracker.Untrack(id, proposal.Result{Error: stacktrace.NewErrorWithCode(dsserr.Unavailable, "proposal %s was applied through a snapshot", id)})
	}
	c.commitC <- proposal.EntryCommit{Snapshot: env.AppSnapshot}

	c.confState = snap.GetMetadata().GetConfState()
	c.snapshotIndex.Store(snap.GetMetadata().GetIndex())
	c.appliedIndex = snap.GetMetadata().GetIndex()
	return nil
}

// publishEntries applies entries and, once enough entries were applied since the last snapshot and none is in progress,
// starts a background goroutine taking a snapshot at the last applied index. Its result is received from snapshotDoneC.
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

	// Ensure no snapshot is already running and wait for all entries to be applied before updating the applied index and potentially triggering a snapshot.
	wg.Wait()
	c.appliedIndex = entries[len(entries)-1].GetIndex()
	if c.snapshotDoneC != nil || c.appliedIndex-c.snapshotIndex.Load() < c.snapshotInterval {
		return nil
	}

	start := time.Now()
	index, confState := c.appliedIndex, c.confState
	members, removed := c.membership.Clone()
	appliedProposals := maps.Clone(c.appliedProposals)
	parameters, dedupFloor := *c.parameters.Load(), c.dedupFloor
	getAppSnapshot := c.getAppSnapshot()
	doneC := make(chan error, 1)
	c.snapshotDoneC = doneC
	go func() {
		doneC <- c.snapshot(start, index, confState, members, removed, appliedProposals, parameters, dedupFloor, getAppSnapshot)
	}()
	return nil
}

// snapshot encodes and persists the snapshot at index.
func (c *consumer) snapshot(start time.Time, index uint64, confState *raftpb.ConfState, members, removed membership.Members, appliedProposals map[string]time.Time, parameters Parameters, dedupFloor time.Time, getAppSnapshot func() (*proposalpb.Snapshot, error)) error {
	data, err := encodeSnapshot(members, removed, appliedProposals, parameters, dedupFloor, getAppSnapshot)
	if err != nil {
		return stacktrace.Propagate(err, "failed to encode snapshot")
	}

	if err := c.storage.TriggerSnapshot(index, confState, data); err != nil {
		return stacktrace.Propagate(err, "failed to trigger snapshot")
	}

	c.metrics.recordSnapshot(context.Background(), start)
	c.snapshotIndex.Store(index)
	return nil
}

// waitSnapshot waits for the snapshot in progress, if any, and returns its result.
func (c *consumer) waitSnapshot() error {
	if c.snapshotDoneC == nil {
		return nil
	}
	err := <-c.snapshotDoneC
	c.snapshotDoneC = nil
	return err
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

	if c.skipProposal(prop.ID, prop.Timestamp) {
		return nil
	}

	if set := prop.Payload.GetConsensusPayload().GetSetParameters(); set != nil {
		parameters := parametersFromProto(set)
		c.dedupFloor = c.dedupThreshold()
		c.parameters.Store(&parameters)
		c.logger.Info("set parameters", zap.Duration("dedup_window", parameters.DedupWindow))
		c.tracker.Untrack(prop.ID, proposal.Result{})
		return nil
	}

	applyDoneC := make(chan proposal.Result, 1)
	wg.Go(func() {
		// Ensure that the tracker is cleaned up.
		c.tracker.Untrack(prop.ID, <-applyDoneC)
	})

	c.commitC <- proposal.EntryCommit{Prop: prop, Done: applyDoneC}
	return nil
}

// dedupThreshold returns the timestamp before which proposals are refused.
func (c *consumer) dedupThreshold() time.Time {
	threshold := c.newestProposal.Add(-c.parameters.Load().DedupWindow)
	if threshold.Before(c.dedupFloor) {
		return c.dedupFloor
	}
	return threshold
}

// skipProposal reports whether the proposal id at timestamp must not be applied, because it was already applied or is
// older than the deduplication window, in which case it is untracked with an error. Otherwise it records id as applied.
func (c *consumer) skipProposal(id string, timestamp time.Time) bool {
	if _, ok := c.appliedProposals[id]; ok {
		c.logger.Debug("skipping duplicate proposal", zap.String("proposal_id", id))
		return true
	}
	if timestamp.Before(c.dedupThreshold()) {
		c.tracker.Untrack(id, proposal.Result{Error: stacktrace.NewErrorWithCode(dsserr.Unavailable, "proposal %s is older than the deduplication window", id)})
		return true
	}
	c.appliedProposals[id] = timestamp
	if timestamp.After(c.newestProposal) {
		c.newestProposal = timestamp
	}
	if c.newestProposal.Sub(c.lastPrune) >= dedupPruneInterval {
		c.lastPrune = c.newestProposal
		threshold := c.dedupThreshold()
		for id, ts := range c.appliedProposals {
			if ts.Before(threshold) {
				delete(c.appliedProposals, id)
			}
		}
	}
	return false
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
		var pbCtx proposalpb.ConfChangeContext
		if err := proto.Unmarshal(cc.GetContext(), &pbCtx); err != nil {
			return stacktrace.Propagate(err, "failed to unmarshal context of config change adding node %d", cc.GetNodeId())
		}
		c.membership.AddNode(cc.GetNodeId(), membership.Member{URL: pbCtx.GetPeerUrl()})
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
		cctx = confChangeContext{ID: pbCtx.GetId(), URL: pbCtx.GetPeerUrl(), AutoPromote: pbCtx.GetAutoPromote(), Timestamp: pbCtx.GetTimestamp().AsTime()}
	}

	if c.skipProposal(cctx.ID, cctx.Timestamp) {
		return nil
	}

	if len(cc.GetChanges()) != 1 {
		err = stacktrace.NewErrorWithCode(dsserr.BadRequest, "expected exactly one change, got %d", len(cc.GetChanges()))
	} else {
		err = c.membership.ValidateConfChange(cc.GetChanges()[0], cctx.URL, cctx.AutoPromote)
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
	case raftpb.ConfChangeAddNode, raftpb.ConfChangeAddLearnerNode:
		learner := change.GetType() == raftpb.ConfChangeAddLearnerNode
		if c.membership.IsMember(change.GetNodeId()) {
			c.membership.SetLearner(change.GetNodeId(), learner)
		} else {
			c.membership.AddNode(change.GetNodeId(), membership.Member{URL: cctx.URL, Learner: learner, AutoPromote: cctx.AutoPromote})
		}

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
