package consensus

import (
	"context"
	"errors"
	"time"

	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/dss/pkg/raftstore/consensus/membership"
	"github.com/interuss/dss/pkg/raftstore/consensus/node"
	"github.com/interuss/dss/pkg/raftstore/transport"
	"github.com/interuss/stacktrace"
	"go.etcd.io/raft/v3/raftpb"
	"go.uber.org/zap"
)

// While a learner is behind the leader, its lag is logged once every autoPromoteLogEvery checks.
const autoPromoteLogEvery = 10

// maxFailureDelay caps the delay between checks after failures.
const maxFailureDelay = time.Minute

// reconciler reconciles the group's view of this node with its actual state.
type reconciler struct {
	logger    *zap.Logger
	nodeID    uint64
	publicURL string
	// interval is the period of the checks and the timeout of each fetch they make.
	interval time.Duration
	// retryDelay is the delay before the check following a failure, doubled after each consecutive failure.
	retryDelay time.Duration

	node       *node.NodeState
	transport  *transport.Transport
	membership *membership.Membership
	// stopC and doneC are those of the raft updates consumer.
	stopC <-chan struct{}
	doneC <-chan struct{}

	ready             func() bool
	proposeConfChange func(ctx context.Context, change *raftpb.ConfChangeSingle, changeCtx confChangeContext) error

	promotion promotionState
}

// promotionState is the state kept by reconcilePromotion between checks.
type promotionState struct {
	// waiting is whether this node was seen waiting to be promoted.
	waiting bool
	// target is the applied index of the leader at the previous check, 0 if unknown.
	target uint64
	// behind is the number of consecutive checks this node was behind target.
	behind int
}

func (c *Consensus) newReconciler(logger *zap.Logger) *reconciler {
	return &reconciler{
		logger:            logger,
		nodeID:            c.nodeID,
		publicURL:         c.publicURL,
		interval:          time.Duration(c.config.ElectionTick) * c.tickInterval,
		retryDelay:        c.retryDelay,
		node:              c.node,
		transport:         c.transport,
		membership:        c.membership,
		stopC:             c.consumer.stopC,
		doneC:             c.consumer.doneC,
		ready:             c.Ready,
		proposeConfChange: c.proposeConfChange,
	}
}

// start starts a goroutine that, once per election timeout, reconciles the group's view of this node with its actual state.
// Specifically, it reconciles the node's role (see reconcilePromotion) and its URL (see reconcileURL).
// After a failed check, the next one waits retryDelay, doubled after each consecutive failure up to maxFailureDelay.
// The goroutine stops once both are reconciled, or when ctx is done or the raft updates consumer stops.
func (r *reconciler) start(ctx context.Context) {
	go func() {
		// stepCtx stops the proposals of the steps, which retry until applied, when the raft updates consumer stops.
		stepCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		go func() {
			select {
			case <-r.stopC:
			case <-r.doneC:
			case <-stepCtx.Done():
			}
			cancel()
		}()

		timer := time.NewTimer(r.interval)
		defer timer.Stop()
		var promotionDone, urlDone bool
		var failureDelay time.Duration
		for {
			select {
			case <-ctx.Done():
				r.logger.Info("reconcile stopped: the service is stopping")
				return
			case <-r.stopC:
				r.logger.Info("reconcile stopped: the Raft group is stopping")
				return
			case <-r.doneC:
				r.logger.Info("reconcile stopped: the raft updates consumer exited")
				return
			case <-timer.C:
				self, isMember := r.membership.Member(r.nodeID)
				if !isMember {
					timer.Reset(r.interval)
					continue
				}
				var retry []error
				if !urlDone {
					var err error
					urlDone, err = r.reconcileURL(stepCtx, self.URL)
					switch {
					case err == nil:
					case urlDone:
						r.logger.Error("reconcile of the URL gave up", zap.Error(err))
					default:
						retry = append(retry, err)
					}
				}
				if !promotionDone {
					var err error
					promotionDone, err = r.reconcilePromotion(stepCtx, self)
					switch {
					case err == nil:
					case promotionDone:
						r.logger.Error("reconcile of the promotion gave up", zap.Error(err))
					default:
						retry = append(retry, err)
					}
				}
				if urlDone && promotionDone {
					return
				}
				if err := errors.Join(retry...); err != nil {
					failureDelay = min(max(2*failureDelay, r.retryDelay), maxFailureDelay)
					r.logger.Warn("reconcile check failed, retrying", zap.Duration("retryIn", failureDelay), zap.Error(err))
					timer.Reset(failureDelay)
				} else {
					failureDelay = 0
					timer.Reset(r.interval)
				}
			}
		}
	}()
}

// reconcileURL proposes the URL update to --raft_peer_url if needed.
// It returns whether no more checks are needed, and an error if this check failed.
func (r *reconciler) reconcileURL(ctx context.Context, recordedURL string) (bool, error) {
	if recordedURL == r.publicURL {
		return true, nil
	}
	if !r.ready() {
		return false, nil
	}

	err := r.proposeConfChange(ctx, &raftpb.ConfChangeSingle{Type: raftpb.ConfChangeUpdateNode.Enum(), NodeId: new(r.nodeID)}, confChangeContext{URL: r.publicURL})
	switch code := stacktrace.GetCode(err); {
	case err == nil:
		r.logger.Info("updated the URL of this node in the group", zap.String("recordedURL", recordedURL), zap.String("raftPeerURL", r.publicURL))
		return true, nil
	// AlreadyExists: another member uses this URL, the update cannot succeed until this node restarts with another URL.
	case code == dsserr.BadRequest || code == dsserr.AlreadyExists:
		return true, stacktrace.Propagate(err, "the update of the URL of this node in the group from %s to %s was rejected", recordedURL, r.publicURL)
	default:
		return false, stacktrace.Propagate(err, "failed to update the URL of this node in the group from %s to %s", recordedURL, r.publicURL)
	}
}

// reconcilePromotion promotes self, this node, to voter once it has applied the leader's applied index of the previous
// check if it is a learner added with AutoPromote.
// A learner that applies entries no faster than the group writes them never catches up, and stays a learner.
// It returns whether no more checks are needed: this node was not added with AutoPromote, or it was promoted, and an
// error if this check failed. A learner still catching up is not a failure.
func (r *reconciler) reconcilePromotion(ctx context.Context, self membership.Member) (bool, error) {
	s := &r.promotion
	if !self.AutoPromote {
		if s.waiting {
			r.logger.Info("auto-promote stopped: this node is no longer waiting to be promoted", zap.Bool("learner", self.Learner))
		} else {
			r.logger.Info("auto-promote not needed: this node was not added with auto-promote")
		}
		return true, nil
	}
	if !s.waiting {
		s.waiting = true
		r.logger.Info("waiting to be promoted once caught up with the leader")
	}

	status := r.node.RaftNode().Status()
	leader, ok := r.membership.Member(status.Lead)
	if !ok {
		s.target = 0
		return false, nil
	}
	fetchCtx, cancel := context.WithTimeout(ctx, r.interval)
	peer, err := r.transport.FetchPeer(fetchCtx, leader.URL)
	cancel()
	if err != nil {
		s.target = 0
		return false, stacktrace.Propagate(err, "failed to fetch the applied index of the leader %d", status.Lead)
	}
	caughtUp := false
	if s.target != 0 {
		caughtUp = status.Applied >= s.target
		if !caughtUp {
			s.behind++
			if s.behind%autoPromoteLogEvery == 0 {
				r.logger.Info("this learner is not caught up with the leader yet",
					zap.Uint64("appliedIndex", status.Applied), zap.Uint64("targetAppliedIndex", s.target), zap.Int("checks", s.behind))
			}
		}
	}
	s.target = peer.AppliedIndex
	if !caughtUp {
		return false, nil
	}
	s.behind = 0

	err = r.proposeConfChange(ctx, &raftpb.ConfChangeSingle{Type: raftpb.ConfChangeAddNode.Enum(), NodeId: new(r.nodeID)}, confChangeContext{})
	if err != nil {
		return false, stacktrace.Propagate(err, "failed to promote this node to voter")
	}
	r.logger.Info("promoted this node to voter")
	return true, nil
}
