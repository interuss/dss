package consensus

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync/atomic"
	"time"
	"uuid"

	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/dss/pkg/logging"
	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/raftstore/consensus/membership"
	"github.com/interuss/dss/pkg/raftstore/consensus/node"
	"github.com/interuss/dss/pkg/raftstore/consensus/proposal"
	"github.com/interuss/dss/pkg/raftstore/consensus/storage"
	params "github.com/interuss/dss/pkg/raftstore/params"
	"github.com/interuss/dss/pkg/raftstore/transport"
	"github.com/interuss/stacktrace"
	"go.etcd.io/raft/v3"
	"go.etcd.io/raft/v3/raftpb"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

type Consensus struct {
	logger *zap.Logger

	nodeID    uint64
	publicURL string
	// config is used to start the raft node.
	config *raft.Config

	tickInterval time.Duration
	// retryDelay is the initial delay before retrying a request not served by Raft, doubled after each retry.
	retryDelay time.Duration

	node      *node.NodeState
	transport *transport.Transport
	consumer  *consumer

	storage *storage.Storage
	commitC chan<- proposal.EntryCommit

	leader        *leaderRoutines
	leaderTracker *leaderTracker
	tracker       *proposal.WriteTracker
	readTracker   *proposal.ReadTracker

	// confChangeC holds a token while a config change proposed by this node is in flight.
	confChangeC chan struct{}

	membership *membership.Membership
	metrics    *metrics
}

func NewConsensus(ctx context.Context, logger *zap.Logger, connectParams params.ConnectParameters, provider func() func() (*proposalpb.Snapshot, error), commitC chan<- proposal.EntryCommit) (*Consensus, error) {
	l, err := transport.DefaultListener()
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to get the listener")
	}
	return newConsensus(ctx, logger, connectParams, provider, commitC, l)
}

func newConsensus(ctx context.Context, logger *zap.Logger, connectParams params.ConnectParameters, provider func() func() (*proposalpb.Snapshot, error), commitC chan<- proposal.EntryCommit, l *transport.Listener) (*Consensus, error) {
	storage, nodeID, hasState, err := storage.New(ctx, logger.With(zap.String("component", "storage")), connectParams.DataDir, connectParams.SnapshotCatchupEntries, connectParams.Purge)
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to initialize storage")
	}

	nodeUrl, err := connectParams.RaftPeerUrl()
	if err != nil {
		_ = storage.Close()
		return nil, stacktrace.Propagate(err, "failed to get the URL of the node")
	}

	config := connectParams.RaftConfig(nodeID, storage)
	config.Logger = &ZapRaftLogger{sugar: logger.WithOptions(zap.AddCallerSkip(1)).Sugar()}

	consensus := &Consensus{
		logger: logging.WithValuesFromContext(ctx, logger).With(zap.Uint64("nodeID", nodeID)),

		nodeID:       nodeID,
		publicURL:    nodeUrl.String(),
		config:       config,
		tickInterval: connectParams.TickInterval,
		retryDelay:   2 * time.Duration(config.ElectionTick) * connectParams.TickInterval,
		node:         node.NewNodeState(),

		storage: storage,
		commitC: commitC,

		leader:        &leaderRoutines{},
		leaderTracker: newLeaderTracker(),
		tracker:       proposal.NewWriteTracker(),
		readTracker:   proposal.NewReadTracker(),

		confChangeC: make(chan struct{}, 1),
	}

	consensus.transport, err = transport.New(ctx, consensus.logger, nodeID, connectParams.GroupClusterID, nodeUrl, transport.NewTLSInfo(connectParams, logger), consensus, consensus.Node, l)
	if err != nil {
		_ = storage.Close()
		return nil, stacktrace.Propagate(err, "failed to initialize transport")
	}

	consensus.membership = membership.New(nodeID, consensus.transport)

	var snapshotIndex atomic.Uint64
	consensus.metrics, err = newMetrics(
		connectParams.Group,
		nodeID,
		consensus.publicURL,
		func(id uint64) string {
			mem, _ := consensus.membership.Member(id)
			return mem.URL
		},
		consensus.node,
		consensus.storage,
		&snapshotIndex,
		consensus.tracker,
		consensus.readTracker,
		consensus.transport.LeaderStats(),
	)
	if err != nil {
		consensus.transport.Close()
		_ = storage.Close()
		return nil, stacktrace.Propagate(err, "failed to register raft metrics")
	}

	consensus.consumer, err = newConsumer(
		consensus.logger,
		nodeID,
		consensus.node,
		connectParams.TickInterval,
		connectParams.SnapshotIntervalEntries,
		consensus.storage,
		&snapshotIndex,
		consensus.transport,
		consensus.membership,
		consensus.tracker,
		consensus.readTracker,
		consensus.leader,
		consensus.leaderTracker,
		consensus.metrics,
		provider,
		commitC,
	)
	if err != nil {
		_ = consensus.metrics.unregister()
		consensus.transport.Close()
		_ = storage.Close()
		return nil, stacktrace.Propagate(err, "failed to initialize consumer")
	}

	switch {
	case consensus.membership.IsIDRemoved(nodeID):
		consensus.logger.Warn("this node was removed from the Raft group")
		consensus.node.SetRemoved()
	case hasState:
		consensus.logger.Info("restarting raft node", zap.String("address", nodeUrl.String()))
		consensus.startNode(func() raft.Node { return raft.RestartNode(consensus.config) })
	default:
		consensus.logger.Info("waiting to be added to a Raft group or to bootstrap one", zap.String("address", nodeUrl.String()))
	}
	consensus.startAutoPromote(ctx, consensus.logger.With(zap.String("component", "autopromote")))
	consensus.startReplace(ctx, consensus.logger.With(zap.String("component", "replace")))

	return consensus, nil
}

// startNode makes this node a member of the group with the raft node returned by newNode and starts the consumer of
// its updates, if this node is waiting. It returns whether the raft node was started, and the state of this node.
func (c *Consensus) startNode(newNode func() raft.Node) (bool, node.State) {
	started, state := c.node.Start(newNode)
	if started {
		c.consumer.startRaftUpdatesConsumer()
	}
	return started, state
}

// Attempt to transfer leadership,  stops the Raft node and closes its WAL. Call it only once.
func (c *Consensus) Stop(ctx context.Context) error {
	c.logger.Info("stopping consensus")
	c.transferLeadership(ctx)
	if err := c.metrics.unregister(); err != nil {
		c.logger.Error("failed to unregister raft metrics", zap.Error(err))
	}
	close(c.consumer.stopC)

	c.transport.Close()

	var err error
	// only a member still runs a raft node and its consumer
	if raftNode, state := c.node.Get(); state == node.Member {
		select {
		case <-c.consumer.doneC:
		case <-ctx.Done():
			err = stacktrace.Propagate(ctx.Err(), "the raft updates consumer did not exit")
		}
		raftNode.Stop()
		c.logger.Info("raft node stopped")
	}

	if walErr := c.storage.Close(); walErr != nil {
		return errors.Join(err, stacktrace.Propagate(walErr, "failed to close the WAL"))
	}
	c.logger.Info("WAL closed")
	return err
}

// HandleReadPayload blocks until the read-only proposal is served via ReadIndex or until ctx is cancelled.
// ReadIndex confirms (via a quorum-backed leader check) the current commit index, waits for this
// node's own appliedIndex to catch up to it, and only then executes the read against local state.
// This gives the same linearizability guarantee as proposing through the log, without writing an
// entry that every node would otherwise have to persist and replicate.
func (c *Consensus) HandleReadPayload[Result any](ctx context.Context, payload *proposalpb.Payload) (Result, error) {
	defer c.metrics.recordProposal(ctx, time.Now(), "read")

	var zero Result
	prop := proposal.New(ctx, c.nodeID, payload)

	raftNode, err := c.readyNode(ctx)
	if err != nil {
		return zero, err
	}

	ready := c.readTracker.Track(prop.ID)

	_, err = c.retry[struct{}](ctx, prop.ID, func() error {
		if err := raftNode.ReadIndex(ctx, []byte(prop.ID)); err != nil {
			return stacktrace.Propagate(err, "failed to request read index from Raft")
		}
		return nil
	}, ready)
	if err != nil {
		c.readTracker.Untrack(prop.ID)
		return zero, err
	}

	applyDoneC := make(chan proposal.Result, 1)
	select {
	case c.commitC <- proposal.EntryCommit{Prop: prop, ReadOnly: true, Done: applyDoneC}:
	case <-ctx.Done():
		return zero, ctx.Err()
	}

	select {
	case res := <-applyDoneC:
		return proposal.UnwrapResult[Result](prop.Name(), res)
	case <-ctx.Done():
		return zero, ctx.Err()
	}
}

// HandleWritePayload blocks until the proposal is committed and applied / dropped or until ctx is cancelled.
func (c *Consensus) HandleWritePayload[Result any](ctx context.Context, payload *proposalpb.Payload) (Result, error) {
	defer c.metrics.recordProposal(ctx, time.Now(), "write")

	var zero Result
	prop := proposal.New(ctx, c.nodeID, payload)

	raftNode, err := c.readyNode(ctx)
	if err != nil {
		return zero, err
	}

	buf, err := prop.Encode()
	if err != nil {
		return zero, stacktrace.Propagate(err, "failed to encode proposal")
	}

	applied := c.tracker.Track(prop.ID)

	res, err := c.retry[proposal.Result](ctx, prop.ID, func() error {
		if err := raftNode.Propose(ctx, buf); err != nil {
			return stacktrace.Propagate(err, "failed to propose value to Raft")
		}
		return nil
	}, applied)
	if err != nil {
		c.tracker.Untrack(prop.ID, proposal.Result{Error: err})
		return zero, err
	}
	return proposal.UnwrapResult[Result](prop.Name(), res)
}

// retry calls send until done receives, ctx is done, an hour has elapsed or send fails with an error other than raft.ErrProposalDropped.
// send is called again when the leader changes, after tickInterval if it was dropped, or when done does not receive
// within retryDelay, doubled after each retry.
func (c *Consensus) retry[T any](ctx context.Context, proposalID string, send func() error, done <-chan T) (T, error) {
	var zero T
	delay := c.retryDelay
	deadline := time.Now().Add(time.Hour)
	for {
		if !time.Now().Before(deadline) {
			return zero, stacktrace.NewErrorWithCode(dsserr.Unavailable, "proposal %s not served within an hour", proposalID)
		}

		leaderChanged := c.leaderTracker.changed()

		wait := delay
		err := send()
		dropped := errors.Is(err, raft.ErrProposalDropped)
		if dropped {
			c.logger.Debug("dropped, retrying", zap.String("proposal_id", proposalID))
			wait = c.tickInterval
		} else if err != nil {
			return zero, err
		}

		timer := time.NewTimer(min(wait, time.Until(deadline)))
		select {
		case res := <-done:
			timer.Stop()
			return res, nil

		case <-ctx.Done():
			timer.Stop()
			return zero, ctx.Err()

		case <-leaderChanged:
			timer.Stop()
			c.logger.Debug("leader changed, retrying", zap.String("proposal_id", proposalID))

		case <-timer.C:
			if !dropped {
				delay *= 2
				c.logger.Debug("not served in time, retrying", zap.String("proposal_id", proposalID))
			}
		}
	}
}

// AddNodeOptions are the options of AddNode.
type AddNodeOptions struct {
	// Learner adds the node as a learner rather than as a voter.
	Learner bool
	// AutoPromote makes the learner promote itself to voter once it has caught up.
	AutoPromote bool
	// Replace makes the node replace the member at its URL, which it removes once the group keeps enough voters
	// without it.
	Replace bool
}

// AddNode proposes adding the node reachable by its peers at peerURL to the Raft group, as described by opts.
// The ID of the node is read from the node itself, which must be waiting.
// It blocks until the change is applied or ctx is cancelled, and returns the added node as a member of the group.
// It returns a dsserr.AlreadyExists error if the node is not waiting or does not run this group in this cluster, or
// if peerURL is already used by another member without replace, a dsserr.BadRequest error if no member is at peerURL
// with replace, a dsserr.Unavailable error if the node cannot be reached, and a dsserr.PreconditionFailed error if
// this node is not a member of the group.
func (c *Consensus) AddNode(ctx context.Context, peerURL string, opts AddNodeOptions) (node.Info, error) {
	peer, err := c.transport.FetchPeer(ctx, peerURL)
	if err != nil {
		return node.Info{}, stacktrace.Propagate(err, "failed to fetch node at %s", peerURL)
	}
	if peer.URL != peerURL {
		return node.Info{}, stacktrace.NewErrorWithCode(dsserr.BadRequest, "the node at %s describes itself as being at %s", peerURL, peer.URL)
	}
	if peer.State != node.Waiting {
		return node.Info{}, stacktrace.NewErrorWithCode(dsserr.AlreadyExists, "the node at %s is %s, only a waiting node can be added", peerURL, peer.State)
	}

	var replaces uint64
	if opts.Replace {
		ids := c.membership.MembersAt(peerURL)
		switch {
		case len(ids) == 0:
			return node.Info{}, stacktrace.NewErrorWithCode(dsserr.BadRequest, "no member is at %s, there is nothing to replace", peerURL)
		case len(ids) > 1:
			return node.Info{}, stacktrace.NewErrorWithCode(dsserr.BadRequest, "members %v are at %s, a replacement is already in progress: remove the stale member by its ID first", ids, peerURL)
		}
		id := ids[0]
		if id == peer.ID {
			return node.Info{}, stacktrace.NewErrorWithCode(dsserr.BadRequest, "the node at %s is member %d itself, there is nothing to replace", peerURL, id)
		}
		replaces = id
	}

	changeType := raftpb.ConfChangeAddNode
	if opts.Learner {
		changeType = raftpb.ConfChangeAddLearnerNode
	}
	err = c.proposeConfChange(ctx, &raftpb.ConfChangeSingle{Type: changeType.Enum(), NodeId: new(peer.ID)}, confChangeContext{URL: peerURL, AutoPromote: opts.AutoPromote, Replaces: replaces})
	if err != nil {
		return node.Info{}, err
	}
	return node.Info{ID: peer.ID, URL: peerURL, State: node.Member, Learner: opts.Learner, AutoPromote: opts.AutoPromote}, nil
}

// Promote proposes making the learner nodeID a voter of the Raft group. It does nothing if nodeID is already a voter.
// It blocks until the change is applied or ctx is cancelled.
// It returns a dsserr.PreconditionFailed error if this node is not a member of the group.
func (c *Consensus) Promote(ctx context.Context, nodeID uint64) error {
	if mem, ok := c.membership.Member(nodeID); ok && !mem.Learner {
		return nil
	}
	return c.proposeConfChange(ctx, &raftpb.ConfChangeSingle{Type: raftpb.ConfChangeAddNode.Enum(), NodeId: new(nodeID)}, confChangeContext{})
}

// Demote proposes making the voter nodeID a learner of the Raft group. It does nothing if nodeID is already a learner.
// It blocks until the change is applied or ctx is cancelled.
// It returns a dsserr.PreconditionFailed error if this node is not a member of the group.
func (c *Consensus) Demote(ctx context.Context, nodeID uint64) error {
	if mem, ok := c.membership.Member(nodeID); ok && mem.Learner {
		return nil
	}
	return c.proposeConfChange(ctx, &raftpb.ConfChangeSingle{Type: raftpb.ConfChangeAddLearnerNode.Enum(), NodeId: new(nodeID)}, confChangeContext{})
}

// RemoveNode proposes removing nodeID from the Raft group. Its ID is retired and can never be reused.
// It blocks until the change is applied or ctx is cancelled.
// It returns a dsserr.PreconditionFailed error if this node is not a member of the group.
func (c *Consensus) RemoveNode(ctx context.Context, nodeID uint64) error {
	return c.proposeConfChange(ctx, &raftpb.ConfChangeSingle{Type: raftpb.ConfChangeRemoveNode.Enum(), NodeId: new(nodeID)}, confChangeContext{})
}

// Membership describes a Raft group.
type Membership struct {
	// ClusterID identifies the group within the cluster. It is identical on all the members of the group.
	ClusterID uint64
	// LeaderID is the ID in Nodes of the leader of the group, 0 if it is unknown.
	LeaderID uint64
	// Nodes maps the ID of every node that is or was a member of the group to the node.
	// A node's state tells whether it is a member or was removed.
	// Removed IDs can never be reused.
	Nodes map[uint64]node.Info
}

// Members returns the membership of the Raft group as currently known by this node.
// It returns a dsserr.NotFound error while this node is waiting to bootstrap or join the group.
func (c *Consensus) Members() (Membership, error) {
	if c.node.Current() == node.Waiting {
		return Membership{}, stacktrace.NewErrorWithCode(dsserr.NotFound, "this node is waiting to bootstrap or join the Raft group")
	}

	// A node found removed at startup has no raft node, so it knows no leader.
	var leaderID uint64
	if raftNode := c.node.RaftNode(); raftNode != nil {
		leaderID = raftNode.Status().Lead
	}

	return Membership{
		ClusterID: c.transport.ClusterID(),
		LeaderID:  leaderID,
		Nodes:     c.membership.Nodes(),
	}, nil
}

func (c *Consensus) Node() (node.Self, error) {
	raftNode, state := c.node.Get()
	mem, _ := c.membership.Member(c.nodeID)
	self := node.Self{
		ID:      c.nodeID,
		URL:     c.publicURL,
		State:   state,
		Learner: mem.Learner,
	}
	if raftNode != nil {
		self.AppliedIndex = raftNode.Status().Applied
	}
	return self, nil
}

// Bootstrap starts a new Raft group with this node and the waiting nodes at peerURLs as its initial voters, and blocks
// until ctx is cancelled or the group has a leader (bootstrap is completed) which requires a quorum of the initial voters to be reachable.
// Only a waiting node can bootstrap a group, and only with waiting peers, otherwise a dsserr.AlreadyExists error is returned.
// Invalid peerURLs return a dsserr.BadRequest error and an unreachable peer a dsserr.Unavailable error.
func (c *Consensus) Bootstrap(ctx context.Context, peerURLs []string) (Membership, error) {
	urls := []string{c.publicURL}
	ids := []uint64{c.nodeID}
	for _, peerURL := range peerURLs {
		if slices.Contains(urls, peerURL) {
			return Membership{}, stacktrace.NewErrorWithCode(dsserr.BadRequest, "URL %s is listed twice or is the URL of this node", peerURL)
		}
		peer, err := c.transport.FetchPeer(ctx, peerURL)
		if err != nil {
			return Membership{}, stacktrace.Propagate(err, "failed to fetch node at %s", peerURL)
		}
		if peer.URL != peerURL {
			return Membership{}, stacktrace.NewErrorWithCode(dsserr.BadRequest, "the node at %s describes itself as being at %s", peerURL, peer.URL)
		}
		if peer.State != node.Waiting {
			return Membership{}, stacktrace.NewErrorWithCode(dsserr.AlreadyExists, "the node at %s is %s, only a waiting node can be an initial member", peerURL, peer.State)
		}
		if slices.Contains(ids, peer.ID) {
			return Membership{}, stacktrace.NewErrorWithCode(dsserr.BadRequest, "the node at %s has the same ID %d as another initial member", peerURL, peer.ID)
		}
		urls = append(urls, peerURL)
		ids = append(ids, peer.ID)
	}

	// We pass each member as the Context so that every node records its URL when applying the config change.
	peers := make([]raft.Peer, len(urls))
	for i, url := range urls {
		memberCtx, err := proto.Marshal(&proposalpb.ConfChangeContext{PeerUrl: url})
		if err != nil {
			return Membership{}, stacktrace.Propagate(err, "failed to marshal the context of node %s", url)
		}
		peers[i] = raft.Peer{ID: ids[i], Context: memberCtx}
	}

	started, state := c.startNode(func() raft.Node {
		return raft.StartNode(c.config, peers)
	})
	if !started {
		return Membership{}, stacktrace.NewErrorWithCode(dsserr.AlreadyExists, "only a waiting node can bootstrap a Raft group, the state of this node is %s", state)
	}
	c.logger.Info("bootstrapping a new Raft group")

	ticker := time.NewTicker(c.tickInterval)
	defer ticker.Stop()
	for !c.Ready() {
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return Membership{}, ctx.Err()
		}
	}
	return c.Members()
}

// RunAsLeader runs fn in the background when this node is the leader of the group.
// The context of fn derives from ctx and is canceled when this node stops being the leader or the raft updates consumer exits.
// fn must return once its context is done, otherwise it keeps running after this node stops being the leader.
func (c *Consensus) RunAsLeader(ctx context.Context, fn func(ctx context.Context)) {
	c.leader.add(ctx, fn)
}

// Ready returns whether this node can serve requests, i.e. it is a member of the Raft group, currently knows its leader
// and the Raft group is not stopped.
func (c *Consensus) Ready() bool {
	select {
	case <-c.consumer.stopC:
		return false
	case <-c.consumer.doneC:
		return false
	default:
	}

	select {
	case <-c.consumer.readyC:
	default:
		return false
	}

	return c.node.RaftNode().Status().Lead != raft.None

}

// readyNode returns the raft node, waiting up to an election timeout for this node to be ready,
// or a dsserr.Unavailable error if this node cannot serve requests.
func (c *Consensus) readyNode(ctx context.Context) (raft.Node, error) {
	timeout := time.After(time.Duration(c.config.ElectionTick) * c.tickInterval)
	for !c.Ready() {
		select {
		case <-time.After(c.tickInterval):
		case <-timeout:
			return nil, stacktrace.NewErrorWithCode(dsserr.Unavailable, "this node is not ready to serve requests, its Raft group has no leader or is stopped")
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return c.node.Member()
}

// proposeConfChange proposes a single membership change and blocks until it is applied or ctx is cancelled.
// Note that Raft only allows one config change in flight: a change proposed while another one is pending
// is silently dropped by the leader, so the change is proposed again until it is applied (see retry).
// The changes proposed by this node are queued, so that they do not drop each other.
func (c *Consensus) proposeConfChange(ctx context.Context, change *raftpb.ConfChangeSingle, cctx confChangeContext) error {
	select {
	case c.confChangeC <- struct{}{}:
	case <-ctx.Done():
		return ctx.Err()
	}
	defer func() { <-c.confChangeC }()

	raftNode, err := c.node.Member()
	if err != nil {
		return stacktrace.PropagateWithCode(err, dsserr.PreconditionFailed, "only a member of the Raft group can change its membership")
	}

	err = c.membership.ValidateConfChange(change, cctx.URL, cctx.AutoPromote, cctx.Replaces)
	if err != nil {
		return err
	}

	cctx.ID = uuid.New().String()
	cctx.Timestamp = time.Now().UTC()

	ctxBuf, err := proto.Marshal(&proposalpb.ConfChangeContext{Id: cctx.ID, PeerUrl: cctx.URL, AutoPromote: cctx.AutoPromote, Timestamp: timestamppb.New(cctx.Timestamp), Replaces: cctx.Replaces})
	if err != nil {
		return stacktrace.Propagate(err, "failed to marshal config change context")
	}

	cc := &raftpb.ConfChangeV2{
		Changes: []*raftpb.ConfChangeSingle{change},
		Context: ctxBuf,
	}

	applied := c.tracker.Track(cctx.ID)

	res, err := c.retry[proposal.Result](ctx, cctx.ID, func() error {
		if err := raftNode.ProposeConfChange(ctx, cc); err != nil {
			return stacktrace.Propagate(err, "failed to propose config change to Raft")
		}
		return nil
	}, applied)
	if err != nil {
		c.tracker.Untrack(cctx.ID, proposal.Result{Error: err})
		return err
	}
	// proposal.Result.Result is always nil for config changes (see applyConfigChangeV2), so we only check the error.
	return res.Error
}

// Process implements the rafthttp.Raft interface.
// It is called by the transport when a message is received from another Raft node.
func (c *Consensus) Process(ctx context.Context, m *raftpb.Message) error {
	if m.GetTo() != c.nodeID {
		return httpError{code: http.StatusBadRequest, msg: fmt.Sprintf("received a message for node %d, this node is %d", m.GetTo(), c.nodeID)}
	}
	if c.membership.IsIDRemoved(m.GetFrom()) {
		c.logger.Warn("rejected a message from a removed node", zap.Uint64("from", m.GetFrom()))
		return httpError{code: http.StatusForbidden, msg: "the sender was removed from the Raft group"}
	}

	raftNode, state := c.node.Get()
	if state == node.Waiting {
		// A waiting node only receives messages from the leader of a group it was added to, so it means that it is joining the group.
		// It starts with no peers, which raft.RestartNode allows unlike raft.StartNode,
		// and learns the configuration and the application state of the group from the leader.
		if started, _ := c.startNode(func() raft.Node { return raft.RestartNode(c.config) }); started {
			c.logger.Info("joining the Raft group", zap.Uint64("from", m.GetFrom()))
		}
		// The raft node was started either above or concurrently, by another message or by Bootstrap.
		raftNode, state = c.node.Get()
		// at this point state is not 'waiting' anymore and thus 'raftNode' is non-nil
	}
	if state == node.Removed {
		return httpError{code: http.StatusServiceUnavailable, msg: "this node was removed from the Raft group"}
	}
	if err := raftNode.Step(ctx, m); err != nil {
		if errors.Is(err, raft.ErrStopped) {
			return httpError{code: http.StatusServiceUnavailable, msg: "this node is stopped"}
		}
		return err // here returning a non httpError means that rafthttp will internally panic and abruptly close the connection with the client
	}
	return nil
}

// httpError is returned by Process so rafthttp answers with an HTTP status instead of panicking in pipelineHandler.
// A 403 Forbidden tells a removed sender to stop; other statuses (such as 503) are treated as transient by the sender.
type httpError struct {
	code int
	msg  string
}

func (e httpError) Error() string {
	return e.msg
}

// WriteTo implements the writerToResponse interface of rafthttp.
func (e httpError) WriteTo(w http.ResponseWriter) {
	http.Error(w, e.msg, e.code)
}

// IsIDRemoved implements the rafthttp.Raft interface.
func (c *Consensus) IsIDRemoved(id uint64) bool {
	return c.membership.IsIDRemoved(id)
}

// ReportUnreachable implements the rafthttp.Raft interface.
func (c *Consensus) ReportUnreachable(id uint64) {
	raftNode, err := c.node.Member()
	if err != nil {
		c.logger.Warn("failed to report unreachable node", zap.Uint64("nodeID", id), zap.Error(err))
		return
	}
	raftNode.ReportUnreachable(id)
}

// ReportSnapshot implements the rafthttp.Raft interface.
func (c *Consensus) ReportSnapshot(id uint64, status raft.SnapshotStatus) {
	raftNode, err := c.node.Member()
	if err != nil {
		c.logger.Warn("failed to report snapshot status", zap.Uint64("nodeID", id), zap.Error(err))
		return
	}
	raftNode.ReportSnapshot(id, status)
}
