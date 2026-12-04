package consensus

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/interuss/dss/pkg/logging"
	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/raftstore/params"
	"github.com/interuss/stacktrace"
	"go.etcd.io/etcd/client/pkg/v3/fileutil"
	"go.etcd.io/etcd/server/v3/etcdserver/api/snap"
	"go.etcd.io/etcd/server/v3/storage/wal"
	"go.etcd.io/etcd/server/v3/storage/wal/walpb"
	"go.etcd.io/raft/v3"
	"go.etcd.io/raft/v3/raftpb"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
)

const (
	walSuffix  = "wal"
	snapSuffix = "snap"
)

// storage persists the Raft log and snapshots and manages the raft in-memory storage.
type storage struct {
	logger      *zap.Logger
	walPath     string
	snapPath    string
	archivePath string

	*raft.MemoryStorage

	wal *wal.WAL
	// walMu serializes wal.Sync, which doesn't lock the WAL, with the WAL writes of triggerSnapshot.
	walMu sync.Mutex

	snapper *snap.Snapshotter

	snapshotCatchUpEntries uint64

	purgeStopC     chan struct{}
	purgeStopOnce  sync.Once
	walPurgeDoneC  <-chan struct{}
	snapPurgeDoneC <-chan struct{}
	// purgeErrC receives the error of a purge that stopped
	purgeErrC chan error
}

// newStorage initializes the storage by loading the latest snapshot and wal entries from the disk
// and applies them to the Raft memory storage. On the first start, the WAL is created with a newly generated node ID.
// It returns the initialized storage, the ID of the node, a boolean indicating whether the storage holds Raft state or
// an error.
func newStorage(ctx context.Context, logger *zap.Logger, dataDir string, snapshotCatchUpEntries uint64, purge params.PurgeParameters) (*storage, uint64, bool, error) {
	logger = logging.WithValuesFromContext(ctx, logger)

	// load the latest snapshot
	snapshotPath := path.Join(dataDir, snapSuffix)
	if !fileutil.Exist(snapshotPath) {
		err := os.MkdirAll(snapshotPath, 0o750)
		if err != nil {
			return nil, 0, false, stacktrace.Propagate(err, "failed to create directory for snapshot storage at: %s", snapshotPath)
		}
	}

	walPath := path.Join(dataDir, walSuffix)

	snapper := snap.New(logger, snapshotPath)

	var (
		w        *wal.WAL
		err      error
		snapshot *raftpb.Snapshot
	)
	if !wal.Exist(walPath) {
		nodeID, err := generateNodeID()
		if err != nil {
			return nil, 0, false, stacktrace.Propagate(err, "failed to generate node ID")
		}
		metadata, err := proto.Marshal(&proposalpb.Identity{NodeId: nodeID})
		if err != nil {
			return nil, 0, false, stacktrace.Propagate(err, "failed to marshal node identity")
		}

		if err = os.MkdirAll(walPath, 0o750); err != nil {
			return nil, 0, false, stacktrace.Propagate(err, "failed to create directory for wal storage at: %s", walPath)
		}
		w, err = wal.Create(logger, walPath, metadata)
		if err != nil {
			return nil, 0, false, stacktrace.Propagate(err, "failed to create wal at: %s", walPath)
		}
		if err = w.Close(); err != nil {
			return nil, 0, false, stacktrace.Propagate(err, "failed to close wal at: %s", walPath)
		}
		logger.Info("generated new node ID", zap.Uint64("nodeID", nodeID))
		snapshot = &raftpb.Snapshot{}
	} else {
		snapshot, err = loadSnapshot(logger, walPath, snapper)
		if err != nil {
			return nil, 0, false, stacktrace.Propagate(err, "failed to load snapshot")
		}
	}

	// open the wal at the given snapshot and get all subsequent entries
	var (
		metadata []byte
		state    *raftpb.HardState
		entries  []*raftpb.Entry
		repaired bool
	)
	for {
		w, err = wal.Open(logger, walPath, &walpb.Snapshot{
			Index:     new(snapshot.GetMetadata().GetIndex()),
			Term:      new(snapshot.GetMetadata().GetTerm()),
			ConfState: snapshot.GetMetadata().GetConfState(),
		})
		if err != nil {
			return nil, 0, false, stacktrace.Propagate(err, "failed to open wal with index %d, term %d and confstate %v at: %s", snapshot.GetMetadata().GetIndex(), snapshot.GetMetadata().GetTerm(), snapshot.GetMetadata().GetConfState(), walPath)
		}

		metadata, state, entries, err = w.ReadAll()
		if err == nil {
			break
		}
		if closeErr := w.Close(); closeErr != nil {
			return nil, 0, false, stacktrace.Propagate(closeErr, "failed to close wal at: %s", walPath)
		}
		if repaired || !errors.Is(err, io.ErrUnexpectedEOF) {
			return nil, 0, false, stacktrace.Propagate(err, "failed to read wal state and entries")
		}
		if !wal.Repair(logger, walPath) {
			return nil, 0, false, stacktrace.Propagate(err, "failed to repair wal at: %s", walPath)
		}
		logger.Warn("repaired wal by truncating its torn last record", zap.String("path", walPath), zap.Error(err))
		repaired = true
	}

	var id proposalpb.Identity
	if err := proto.Unmarshal(metadata, &id); err != nil {
		return nil, 0, false, stacktrace.Propagate(err, "failed to read the node identity from the wal at %s", walPath)
	}

	// initialize the raft memory storage with the loaded snapshot and wal entries
	raftMemoryStorage := raft.NewMemoryStorage()
	if !raft.IsEmptySnap(snapshot) {
		err = raftMemoryStorage.ApplySnapshot(snapshot)
		if err != nil {
			return nil, 0, false, stacktrace.Propagate(err, "failed to apply snapshot to raft memory storage")
		}
	}

	err = raftMemoryStorage.SetHardState(state)
	if err != nil {
		return nil, 0, false, stacktrace.Propagate(err, "failed to set hard state to raft memory storage")
	}

	err = raftMemoryStorage.Append(entries)
	if err != nil {
		return nil, 0, false, stacktrace.Propagate(err, "failed to append entries to raft memory storage")
	}

	logger.Info("Loaded previous hardstate and entries to Raft memory storage", zap.Any("hard-state", state), zap.Int("entries-number", len(entries)))

	s := &storage{
		logger:      logger,
		walPath:     walPath,
		snapPath:    snapshotPath,
		archivePath: path.Join(dataDir, "archive"),

		MemoryStorage: raftMemoryStorage,

		wal: w,

		snapper: snapper,

		snapshotCatchUpEntries: snapshotCatchUpEntries,
	}
	s.startPurge(purge)
	// If existing entries, hard state or snapshot were loaded, the storage holds Raft state.
	return s, id.GetNodeId(), !raft.IsEmptySnap(snapshot) || !raft.IsEmptyHardState(state) || len(entries) > 0, nil
}

// generateNodeID returns a random, non-zero node ID.
func generateNodeID() (uint64, error) {
	var b [8]byte
	for {
		if _, err := rand.Read(b[:]); err != nil {
			return 0, stacktrace.Propagate(err, "failed to read random bytes")
		}
		if id := binary.BigEndian.Uint64(b[:]); id != raft.None {
			return id, nil
		}
	}
}

func loadSnapshot(logger *zap.Logger, walPath string, snapshotter *snap.Snapshotter) (*raftpb.Snapshot, error) {
	entries, err := wal.ValidSnapshotEntries(logger, walPath)
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to get valid snapshot entries")
	}

	snapshot, err := snapshotter.LoadNewestAvailable(entries)
	if err != nil {
		if errors.Is(err, snap.ErrNoSnapshot) {
			return &raftpb.Snapshot{}, nil
		}

		return nil, stacktrace.Propagate(err, "failed to load newest available snapshot")
	}

	logger.Info("Loaded snapshot", zap.Uint64("index", snapshot.GetMetadata().GetIndex()), zap.Uint64("term", snapshot.GetMetadata().GetTerm()))
	return snapshot, nil
}

func (s *storage) startPurge(p params.PurgeParameters) {
	s.purgeStopC = make(chan struct{})
	// purgeErrC is buffered for both WAL and snapshot purges so that they never block.
	s.purgeErrC = make(chan error, 2)
	s.purgeWALs(p.MaxWALs, p.Interval)
	s.purgeSnapshots(p.MaxSnapshots, p.Interval)
}

// purgeWALs deletes the oldest WAL segments beyond maxFiles, except those still locked by the WAL.
func (s *storage) purgeWALs(maxFiles uint, interval time.Duration) {
	if maxFiles == 0 {
		return
	}

	// The WAL holds a flock on the segments not yet released by ReleaseLockTo, so purging with flock never deletes a segment not covered by a snapshot.
	doneC, errC := fileutil.PurgeFileWithDoneNotify(s.logger, s.walPath, walSuffix, maxFiles, interval, s.purgeStopC)
	s.walPurgeDoneC = doneC
	go func() {
		<-doneC
		select {
		case err := <-errC:
			s.purgeErrC <- stacktrace.Propagate(err, "stopped purging old WAL segments")
		default:
		}
	}()
}

// purgeSnapshots deletes the oldest snapshots beyond maxFiles.
func (s *storage) purgeSnapshots(maxFiles uint, interval time.Duration) {
	if maxFiles == 0 {
		return
	}

	// The snapshotter doesn't lock its files, so flock would not protect anything. The newest snapshots are kept.
	doneC, errC := fileutil.PurgeFileWithoutFlock(s.logger, s.snapPath, snapSuffix, maxFiles, interval, s.purgeStopC)
	s.snapPurgeDoneC = doneC
	go func() {
		<-doneC
		select {
		case err := <-errC:
			s.purgeErrC <- stacktrace.Propagate(err, "stopped purging old snapshots")
		default:
		}
	}()
}

// stopPurge stops the purge started by startPurge and waits for it to exit.
func (s *storage) stopPurge() {
	s.purgeStopOnce.Do(func() {
		close(s.purgeStopC)
		if s.walPurgeDoneC != nil {
			<-s.walPurgeDoneC
		}
		if s.snapPurgeDoneC != nil {
			<-s.snapPurgeDoneC
		}
	})
}

// close stops the purge before closing the WAL, which releases the flocks protecting the segments from it.
func (s *storage) close() error {
	s.stopPurge()
	return s.wal.Close()
}

// archive moves the WAL and snapshot files to archive/<node ID>, which the raft lib doesn't read, so that the node starts
// as a waiting node with a new ID next time.
func (s *storage) archive(nodeID uint64) error {
	s.stopPurge()
	dest := path.Join(s.archivePath, strconv.FormatUint(nodeID, 10))
	for _, dir := range []struct{ path, pattern string }{{s.walPath, "*.wal"}, {s.snapPath, "*.snap"}} {
		files, err := filepath.Glob(path.Join(dir.path, dir.pattern))
		if err != nil {
			return stacktrace.Propagate(err, "failed to list %s", dir.pattern)
		}
		target := path.Join(dest, path.Base(dir.path))
		if err := os.MkdirAll(target, 0o750); err != nil {
			return stacktrace.Propagate(err, "failed to create %s", target)
		}
		for _, f := range files {
			if err := os.Rename(f, path.Join(target, path.Base(f))); err != nil {
				return stacktrace.Propagate(err, "failed to move %s to %s", f, target)
			}
		}
	}
	s.logger.Info("archived the WAL and the snapshots", zap.String("path", dest))
	return nil
}

// save saves the given snapshot to the snapshotter and the wal.
// The caller is responsible for calling wal.ReleaseLockTo(snapshot.Metadata.Index) after the snapshot is persisted to disk.
func (s *storage) save(snapshot *raftpb.Snapshot) error {
	err := s.snapper.SaveSnap(snapshot)
	if err != nil {
		return stacktrace.Propagate(err, "failed to save snapshot")
	}

	err = s.wal.SaveSnapshot(&walpb.Snapshot{
		Index:     new(snapshot.GetMetadata().GetIndex()),
		Term:      new(snapshot.GetMetadata().GetTerm()),
		ConfState: snapshot.GetMetadata().GetConfState(),
	})
	if err != nil {
		return stacktrace.Propagate(err, "failed to save snapshot to wal")
	}
	return nil
}

// triggerSnapshot creates a snapshot holding data at appliedIndex, persists it and compacts the log.
func (s *storage) triggerSnapshot(appliedIndex uint64, confState *raftpb.ConfState, data []byte) error {
	s.logger.Info("triggering snapshot", zap.Uint64("appliedIndex", appliedIndex))
	snap, err := s.CreateSnapshot(appliedIndex, confState, data)
	if errors.Is(err, raft.ErrSnapOutOfDate) {
		s.logger.Warn("snapshot out of date", zap.Uint64("appliedIndex", appliedIndex))
		return nil
	}
	if err != nil {
		return stacktrace.Propagate(err, "failed to create snapshot from raft memory storage")
	}

	s.walMu.Lock()
	err = s.save(snap)
	if err == nil {
		err = s.wal.ReleaseLockTo(snap.GetMetadata().GetIndex())
	}
	s.walMu.Unlock()
	if err != nil {
		return stacktrace.Propagate(err, "failed to save snapshot")
	}

	compactIndex := uint64(1)
	if appliedIndex > s.snapshotCatchUpEntries {
		compactIndex = appliedIndex - s.snapshotCatchUpEntries
	}

	return s.compactLog(compactIndex)
}

func (s *storage) compactLog(compactIndex uint64) error {
	err := s.Compact(compactIndex)
	if errors.Is(err, raft.ErrCompacted) {
		s.logger.Warn("log already compacted", zap.Uint64("compactIndex", compactIndex))
		return nil
	}
	if err != nil {
		return stacktrace.Propagate(err, "failed to compact raft memory storage at index %d", compactIndex)
	}

	s.logger.Info("compacted log", zap.Uint64("compactIndex", compactIndex))
	return nil
}

func (s *storage) handleReceivedState(snapshot *raftpb.Snapshot, hardState *raftpb.HardState, entries []*raftpb.Entry) error {
	if !raft.IsEmptySnap(snapshot) {
		err := s.save(snapshot)
		if err != nil {
			return stacktrace.Propagate(err, "failed to save snapshot")
		}
	}

	err := s.wal.Save(hardState, entries)
	if err != nil {
		return stacktrace.Propagate(err, "failed to save WAL entries")
	}

	if !raft.IsEmptySnap(snapshot) {
		// the hard state must be on disk before the purge can delete the released segments
		// (see https://github.com/etcd-io/etcd/issues/10219)
		s.walMu.Lock()
		err = s.wal.Sync()
		s.walMu.Unlock()
		if err != nil {
			return stacktrace.Propagate(err, "failed to sync the WAL")
		}
		err := s.ApplySnapshot(snapshot)
		if err != nil {
			return stacktrace.Propagate(err, "failed to apply snapshot")
		}
		if err := s.wal.ReleaseLockTo(snapshot.GetMetadata().GetIndex()); err != nil {
			return stacktrace.Propagate(err, "failed to release the WAL")
		}
	}

	if err := s.Append(entries); err != nil {
		return stacktrace.Propagate(err, "failed to append entries to raft storage")
	}

	return nil
}
