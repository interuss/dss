package consensus

import (
	"context"
	"time"

	"go.etcd.io/raft/v3/raftpb"
	"go.uber.org/zap"
)

// startReplace starts a goroutine that removes the member this node replaces.
// The goroutine stops once this node is a member which replaces no member, or when ctx is done or the raft updates consumer stops.
func (c *Consensus) startReplace(ctx context.Context, logger *zap.Logger) {
	interval := time.Duration(c.config.ElectionTick) * c.tickInterval
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		// waiting is whether the removal was seen not allowed yet.
		var waiting bool
		for {
			select {
			case <-ctx.Done():
				logger.Info("replace stopped: the service is stopping")
				return
			case <-c.consumer.stopC:
				logger.Info("replace stopped: the Raft group is stopping")
				return
			case <-c.consumer.doneC:
				logger.Info("replace stopped: the raft updates consumer exited")
				return
			case <-ticker.C:
				self, isMember := c.membership.Member(c.nodeID)
				if !isMember {
					continue
				}
				if self.Replaces == 0 || !c.membership.IsMember(self.Replaces) {
					return
				}

				removal := &raftpb.ConfChangeSingle{Type: raftpb.ConfChangeRemoveNode.Enum(), NodeId: new(self.Replaces)}
				if err := c.membership.ValidateConfChange(removal, "", false, 0); err != nil {
					if !waiting {
						waiting = true
						logger.Info("waiting to remove the replaced member", zap.Uint64("replacedID", self.Replaces), zap.Error(err))
					}
					continue
				}

				removeCtx, cancel := context.WithTimeout(ctx, interval)
				err := c.RemoveNode(removeCtx, self.Replaces)
				cancel()
				if err != nil {
					logger.Warn("failed to remove the replaced member", zap.Uint64("replacedID", self.Replaces), zap.Error(err))
					continue
				}
				logger.Info("removed the replaced member", zap.Uint64("replacedID", self.Replaces))
				return
			}
		}
	}()
}
