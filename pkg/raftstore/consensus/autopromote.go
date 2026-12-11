package consensus

import (
	"context"
	"time"

	"github.com/interuss/dss/pkg/raftstore/consensus/membership"
	"go.uber.org/zap"
)

// While a learner is behind the leader, its lag is logged once every autoPromoteLogEvery checks.
const autoPromoteLogEvery = 10

// promotionState is the state kept by reconcilePromotion between checks.
type promotionState struct {
	// waiting is whether this node was seen waiting to be promoted.
	waiting bool
	// target is the applied index of the leader at the previous check, 0 if unknown.
	target uint64
	// behind is the number of consecutive checks this node was behind target.
	behind int
}

// reconcilePromotion promotes self, this node, to voter once it has applied the leader's applied index of the previous
// check if it is a learner added with AutoPromote.
// A learner that applies entries no faster than the group writes them never catches up, and stays a learner.
// It returns whether this node needs no more promotion: it was not added with AutoPromote, or it was promoted.
func (c *Consensus) reconcilePromotion(ctx context.Context, logger *zap.Logger, self membership.Member, s *promotionState, timeout time.Duration) bool {
	if !self.AutoPromote {
		if s.waiting {
			logger.Info("auto-promote stopped: this node is no longer waiting to be promoted", zap.Bool("learner", self.Learner))
		} else {
			logger.Info("auto-promote not needed: this node was not added with auto-promote")
		}
		return true
	}
	if !s.waiting {
		s.waiting = true
		logger.Info("waiting to be promoted once caught up with the leader")
	}

	status := c.node.RaftNode().Status()
	leader, ok := c.membership.Member(status.Lead)
	if !ok {
		s.target = 0
		return false
	}
	fetchCtx, cancel := context.WithTimeout(ctx, timeout)
	peer, err := c.transport.FetchPeer(fetchCtx, leader.URL)
	cancel()
	if err != nil {
		logger.Warn("failed to fetch the applied index of the leader", zap.Uint64("leaderID", status.Lead), zap.Error(err))
		s.target = 0
		return false
	}
	caughtUp := false
	if s.target != 0 {
		caughtUp = status.Applied >= s.target
		if !caughtUp {
			s.behind++
			if s.behind%autoPromoteLogEvery == 0 {
				logger.Info("this learner is not caught up with the leader yet",
					zap.Uint64("appliedIndex", status.Applied), zap.Uint64("targetAppliedIndex", s.target), zap.Int("checks", s.behind))
			}
		}
	}
	s.target = peer.AppliedIndex
	if !caughtUp {
		return false
	}
	s.behind = 0

	promoteCtx, cancel := context.WithTimeout(ctx, timeout)
	err = c.Promote(promoteCtx, c.nodeID)
	cancel()
	if err != nil {
		logger.Warn("failed to promote this node to voter", zap.Error(err))
		return false
	}
	logger.Info("promoted this node to voter")
	return true
}
