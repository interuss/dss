package consensus

import (
	"context"
	"time"

	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/stacktrace"
	"go.etcd.io/raft/v3/raftpb"
	"go.uber.org/zap"
)

// reconcileURL proposes the URL update to  --raft_peer_url if needed
func (c *Consensus) reconcileURL(ctx context.Context, logger *zap.Logger, recordedURL string, timeout time.Duration) bool {
	if recordedURL == c.publicURL {
		return true
	}
	if !c.Ready() {
		return false
	}
	fetchCtx, cancel := context.WithTimeout(ctx, timeout)
	self, err := c.transport.FetchPeer(fetchCtx, c.publicURL)
	cancel()
	if err == nil && self.ID != c.nodeID {
		err = stacktrace.NewError("the node at %s is node %d", c.publicURL, self.ID)
	}
	if err != nil {
		logger.Warn("this node is not reachable at its --raft_peer_url, its URL in the group cannot be updated",
			zap.String("recordedURL", recordedURL), zap.String("raftPeerURL", c.publicURL), zap.Error(err))
		return false
	}

	updateCtx, cancel := context.WithTimeout(ctx, timeout)
	err = c.proposeConfChange(updateCtx, &raftpb.ConfChangeSingle{Type: raftpb.ConfChangeUpdateNode.Enum(), NodeId: new(c.nodeID)}, confChangeContext{URL: c.publicURL})
	cancel()
	switch code := stacktrace.GetCode(err); {
	case err == nil:
		logger.Info("updated the URL of this node in the group", zap.String("recordedURL", recordedURL), zap.String("raftPeerURL", c.publicURL))
		return true
	case code == dsserr.BadRequest || code == dsserr.AlreadyExists:
		logger.Error("the update of the URL of this node in the group was rejected",
			zap.String("recordedURL", recordedURL), zap.String("raftPeerURL", c.publicURL), zap.Error(err))
		return true
	default:
		logger.Warn("failed to update the URL of this node in the group, retrying",
			zap.String("recordedURL", recordedURL), zap.String("raftPeerURL", c.publicURL), zap.Error(err))
		return false
	}
}
