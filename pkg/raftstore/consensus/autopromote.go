package consensus

import (
	"context"
	"time"

	"go.uber.org/zap"
)

// While a learner is behind the leader, its lag is logged once every autoPromoteLogEvery checks.
const autoPromoteLogEvery = 10

// startAutoPromote starts a goroutine that promotes this node to voter once it has applied the leader's applied index
// of the previous check if it is a learner added with AutoPromote.
// A learner that applies entries no faster than the group writes them never catches up, and stays a learner.
// The goroutine stops once this node is a member without AutoPromote, or when ctx is done or the raft updates consumer stops.
func (c *Consensus) startAutoPromote(ctx context.Context, logger *zap.Logger) {
	interval := time.Duration(c.config.ElectionTick) * c.tickInterval
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		// waiting is whether this node was seen waiting to be promoted.
		var waiting bool
		// target is the applied index of the leader at the previous check, 0 if unknown.
		var target uint64
		// behind is the number of consecutive checks this node was behind target.
		var behind int
		for {
			select {
			case <-ctx.Done():
				logger.Info("auto-promote stopped: the service is stopping")
				return
			case <-c.consumer.stopC:
				logger.Info("auto-promote stopped: the Raft group is stopping")
				return
			case <-c.consumer.doneC:
				logger.Info("auto-promote stopped: the raft updates consumer exited")
				return
			case <-ticker.C:
				self, isMember := c.membership.Member(c.nodeID)
				if !isMember {
					continue
				}
				if !self.AutoPromote {
					if waiting {
						logger.Info("auto-promote stopped: this node is no longer waiting to be promoted", zap.Bool("learner", self.Learner))
					} else {
						logger.Info("auto-promote not needed: this node was not added with auto-promote")
					}
					return
				}
				if !waiting {
					waiting = true
					logger.Info("waiting to be promoted once caught up with the leader")
				}

				status := c.node.RaftNode().Status()
				leader, ok := c.membership.Member(status.Lead)
				if !ok {
					target = 0
					continue
				}
				fetchCtx, cancel := context.WithTimeout(ctx, interval)
				peer, err := c.transport.FetchPeer(fetchCtx, leader.URL)
				cancel()
				if err != nil {
					logger.Warn("failed to fetch the applied index of the leader", zap.Uint64("leaderID", status.Lead), zap.Error(err))
					target = 0
					continue
				}
				caughtUp := false
				if target != 0 {
					caughtUp = status.Applied >= target
					if !caughtUp {
						behind++
						if behind%autoPromoteLogEvery == 0 {
							logger.Info("this learner is not caught up with the leader yet",
								zap.Uint64("appliedIndex", status.Applied), zap.Uint64("targetAppliedIndex", target), zap.Int("checks", behind))
						}
					}
				}
				target = peer.AppliedIndex
				if !caughtUp {
					continue
				}
				behind = 0

				promoteCtx, cancel := context.WithTimeout(ctx, interval)
				err = c.Promote(promoteCtx, c.nodeID)
				cancel()
				if err != nil {
					logger.Warn("failed to promote this node to voter", zap.Error(err))
					continue
				}
				logger.Info("promoted this node to voter")
				return
			}
		}
	}()
}
