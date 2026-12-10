package consensus

import (
	"context"
	"errors"
	"slices"
	"time"

	"go.uber.org/zap"
)

// A failed Raft group is restarted after a backoff doubling from minBackoff up to maxBackoff. We give up after
// maxRestarts storage failures, or maxCorruptRestarts corrupt failures, within restartWindow.
const (
	minBackoff         = time.Second
	maxBackoff         = time.Minute
	maxRestarts        = 5
	maxCorruptRestarts = 1
	restartWindow      = 10 * time.Minute
)

// failureKind tells how a Raft group that stopped can be started again.
type failureKind string

const (
	kindRemoved   failureKind = "removed"   // the ID of this node was removed from the group, so it can only come back as a new node
	kindTransport failureKind = "transport" // rafthttp reported a critical error, today only that a peer considers this node removed
	kindStorage   failureKind = "storage"   // reading, writing or purging the WAL or the snapshots failed
	kindCorrupt   failureKind = "corrupt"   // data from the WAL or from the leader can't be used
)

// failure is the error on which the raft updates consumer exited.
type failure struct {
	kind failureKind
	err  error
}

func (f *failure) Error() string { return string(f.kind) + ": " + f.err.Error() }

func (f *failure) Unwrap() error { return f.err }

// kindOf returns the kind of err if it is a failure, and kind otherwise.
func kindOf(err error, kind failureKind) failureKind {
	if f, ok := errors.AsType[*failure](err); ok {
		return f.kind
	}
	return kind
}

// restartOnFailure stops the group completely every time its raft updates consumer exits on a failure, then starts it
// again depending on the kind of failure. It returns when Stop is called, or when it gives up (see giveUp).
func (c *Consensus) restartOnFailure(ctx context.Context) {
	defer close(c.doneC)

	var restarts []time.Time // when the group was restarted with a backoff
	for {
		grp := c.group.Load()
		var f *failure
		select {
		case <-c.stopC:
			return
		case f = <-grp.consumer.failedC:
		}

		if err := grp.stop(ctx); err != nil {
			grp.logger.Warn("failed to stop the failed Raft group", zap.Error(err))
		}

		// repeated while the group can't be started again
		for {
			switch f.kind {
			case kindRemoved:
				// its ID can never be used again, so the group starts again as a new waiting node
				if err := grp.storage.Archive(grp.nodeID); err != nil {
					c.giveUp(grp, kindStorage, err)
					return
				}
			case kindTransport:
				// we can't tell if this node was removed, so we leave it to a human to read the error
				c.giveUp(grp, f.kind, f.err)
				return
			default:
				restarts = slices.DeleteFunc(restarts, func(t time.Time) bool { return time.Since(t) >= restartWindow })
				limit := maxRestarts
				if f.kind == kindCorrupt {
					limit = maxCorruptRestarts
				}
				if len(restarts) >= limit {
					c.giveUp(grp, f.kind, f.err)
					return
				}
				backoff := min(minBackoff<<len(restarts), maxBackoff)
				restarts = append(restarts, time.Now())
				grp.logger.Warn("restarting the Raft group", zap.String("kind", string(f.kind)), zap.Duration("backoff", backoff))
				select {
				case <-time.After(backoff):
				case <-c.stopC:
					return
				}
			}

			err := c.startGroup(ctx)
			if err == nil {
				break
			}
			// the stopped group stays, and this is handled like a failure of its storage
			grp.logger.Error("failed to start the Raft group again", zap.Error(err))
			f = &failure{kind: kindStorage, err: err}
		}
	}
}

// giveUp leaves the group stopped, with its data untouched, and reports this node as failed.
func (c *Consensus) giveUp(grp *group, kind failureKind, err error) {
	grp.logger.Error("gave up restarting the Raft group", zap.String("kind", string(kind)), zap.Error(err))
	grp.node.SetFailed()
}
