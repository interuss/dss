package raftstore

import (
	"context"
	"fmt"

	"github.com/interuss/dss/pkg/logging"
	"github.com/interuss/dss/pkg/memstore"
	"github.com/interuss/dss/pkg/raftstore/consensus"
	"github.com/interuss/dss/pkg/raftstore/consensus/proposal"
	raftparams "github.com/interuss/dss/pkg/raftstore/params"
	"github.com/interuss/dss/pkg/raftstore/transport"
	"github.com/interuss/dss/pkg/store"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/interuss/stacktrace"
	"go.uber.org/zap"
)

type RaftRepo[R any] interface {
	memstore.MemRepo[R]

	// Apply is called on every committed entry. The proposal must be applied atomically.
	// The any return mirrors store.OperationHandler.Execute: different requests yield different
	// concrete result types. Callers recover the type via store.TransactWithResult.
	Apply(ctx context.Context, proposal proposal.Proposal) (any, error)
}

type Store[R any] struct {
	logger *zap.Logger

	raftRepo RaftRepo[R]
	cancel   context.CancelFunc
	registry map[string]store.OperationHandler[R]

	*consensus.Consensus

	done chan struct{}
}

func Init[R any](ctx context.Context, logger *zap.Logger, params raftparams.ConnectParameters, r RaftRepo[R], registry map[string]store.OperationHandler[R]) (*Store[R], error) {
	ctx, cancel := context.WithCancel(ctx)

	store := &Store[R]{
		raftRepo: r,
		logger:   logging.WithValuesFromContext(ctx, logger),
		cancel:   cancel,
		registry: registry,
		done:     make(chan struct{}),
	}
	commitC := make(chan proposal.EntryCommit)
	go func() {
		defer close(store.done)
		store.processCommits(ctx, commitC)
	}()

	consensusInstance, err := consensus.NewConsensus(ctx, logger, params, r.GetSnapshot, commitC)
	if err != nil {
		cancel()
		return nil, stacktrace.Propagate(err, "failed to initialize consensus")
	}

	store.Consensus = consensusInstance

	return store, nil
}

// Ready reports whether this node can serve requests and its URL update, if any, is applied.
// Until then, the node cannot receive snapshots, and the nodes of an instance restarted at new URLs one at a time
// wait for it before the next one moves.
func (s *Store[R]) Ready() bool {
	return s.Consensus.Ready() && s.URLApplied()
}

// StartListener starts the listener shared by the Raft groups of this node.
// It must be called before any Raft store is initialized and lives as long as the core-service process.
// It is stopped by StopListener.
// A failure of the listener after it started is reported to onError.
func StartListener(ctx context.Context, logger *zap.Logger, onError func(error)) error {
	params, err := raftparams.GetConnectParameters("")
	if err != nil {
		return stacktrace.Propagate(err, "failed to get raft parameters")
	}

	nodeURL, err := params.RaftPeerUrl()
	if err != nil {
		return stacktrace.Propagate(err, "failed to get the URL of the node")
	}

	err = transport.StartDefaultListener(ctx, logger.With(zap.String("component", "listener")), fmt.Sprintf(":%s", nodeURL.Port()), transport.NewTLSInfo(params, logger), onError)
	if err != nil {
		return stacktrace.Propagate(err, "failed to start the raft listener")
	}
	return nil
}

// StopListener stops the listener started by StartListener.
func StopListener(ctx context.Context) error {
	params, err := raftparams.GetConnectParameters("")
	if err != nil {
		return stacktrace.Propagate(err, "failed to get raft parameters")
	}

	ctx, cancel := context.WithTimeout(ctx, 2*params.ElectionInterval())
	defer cancel()
	err = transport.StopDefaultListener(ctx)
	if err != nil {
		return stacktrace.Propagate(err, "failed to stop the raft listener")
	}
	return nil
}

// Transact proposes the entry to Raft and blocks until it is committed and applied.
func (s *Store[R]) Transact(ctx context.Context, request store.OperationRequest) (any, error) {
	handler, ok := s.registry[request.OperationID()]
	if !ok {
		return nil, stacktrace.NewError("no handler registered for operation %q", request.OperationID())
	}
	payload, err := handler.EncodePayload(request)
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to encode op %q", request.OperationID())
	}
	if handler.IsReadOnly {
		return s.HandleReadPayload[any](ctx, payload)
	}
	return s.HandleWritePayload[any](ctx, payload)
}

// Interact returns the underlying Raft repo which, for every operation, will propose it to Raft and return the results.
func (s *Store[R]) Interact(_ context.Context) (R, error) {
	return s.raftRepo.GetRepo(), nil
}

// Shutdown shuts down the consensus instance and processCommits loop.
func (s *Store[R]) Shutdown(ctx context.Context) error {
	err := s.Stop(ctx)
	s.cancel()
	s.logger.Info("waiting for commit processing goroutine to exit")
	<-s.done
	if err != nil {
		return stacktrace.Propagate(err, "failed to stop consensus")
	}
	return nil
}

// processCommits reads committed entries from the consensus layer and applies them via Apply.
func (s *Store[R]) processCommits(ctx context.Context, commitCh <-chan proposal.EntryCommit) {
	for {
		select {
		case <-ctx.Done():
			s.logger.Info("stopping commit processing loop")
			return
		case commit, ok := <-commitCh:
			if !ok {
				s.logger.Info("commit channel closed, stopping commit processing loop")
				return
			}

			if commit.Snapshot != nil {
				if err := s.raftRepo.RestoreFromSnapshot(commit.Snapshot); err != nil {
					s.logger.Fatal("failed to restore from snapshot", zap.Error(err))
				}
				continue
			}

			proposalCtx := timestamp.NewContext(ctx, commit.Prop.Timestamp)
			// Read-only proposals don't mutate state so checkpoint and restore are unnecessary.
			if !commit.ReadOnly {
				s.raftRepo.Checkpoint()
			}
			result, err := s.raftRepo.Apply(proposalCtx, commit.Prop)
			if err != nil {
				s.logger.Warn("failed to apply proposal, rolling back", zap.String("proposal_id", commit.Prop.ID), zap.String("proposal_type", commit.Prop.Name()), zap.Error(err))
				if !commit.ReadOnly {
					s.raftRepo.Restore()
				}
			}
			commit.Done <- proposal.Result{Result: result, Error: err}
		}
	}
}
