package consensus

import (
	"context"
	"time"

	"go.uber.org/zap"
)

// startReconcile starts a goroutine that, once per election timeout, reconciles the group's view of this node with its actual state.
// Specifically, it reconciles the node's role (see reconcilePromotion) and its URL (see reconcileURL).
// The goroutine stops once both are reconciled, or when ctx is done or the raft updates consumer stops.
func (c *Consensus) startReconcile(ctx context.Context, logger *zap.Logger) {
	interval := time.Duration(c.config.ElectionTick) * c.tickInterval
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		var promotion promotionState
		var promotionDone, urlDone bool
		for {
			select {
			case <-ctx.Done():
				logger.Info("reconcile stopped: the service is stopping")
				return
			case <-c.consumer.stopC:
				logger.Info("reconcile stopped: the Raft group is stopping")
				return
			case <-c.consumer.doneC:
				logger.Info("reconcile stopped: the raft updates consumer exited")
				return
			case <-ticker.C:
				self, isMember := c.membership.Member(c.nodeID)
				if !isMember {
					continue
				}
				if !urlDone {
					urlDone = c.reconcileURL(ctx, logger, self.URL, interval)
				}
				if !promotionDone {
					promotionDone = c.reconcilePromotion(ctx, logger, self, &promotion, interval)
				}
				if urlDone && promotionDone {
					return
				}
			}
		}
	}()
}
