package consensus

import (
	"context"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	dsserr "github.com/interuss/dss/pkg/errors"
	"github.com/interuss/dss/pkg/pb/auxpb"
	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/raftstore/consensus/proposal"
	"github.com/interuss/dss/pkg/raftstore/params"
	"github.com/interuss/dss/pkg/raftstore/transport"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/interuss/stacktrace"
	"github.com/stretchr/testify/require"
	etcdtransport "go.etcd.io/etcd/client/pkg/v3/transport"
	"go.etcd.io/raft/v3/raftpb"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/durationpb"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestConsumerStopsOnPurgeError(t *testing.T) {
	const purgeInterval = 10 * time.Millisecond
	require.NoError(t, transport.StartDefaultListener(t.Context(), zap.NewNop(), "127.0.0.1:0", etcdtransport.TLSInfo{}, func(error) {}))
	t.Cleanup(func() { require.NoError(t, transport.StopDefaultListener(context.Background())) })

	dir := t.TempDir()
	commitC := make(chan proposal.EntryCommit)
	go func() {
		for range commitC {
		}
	}()

	c, err := NewConsensus(t.Context(), zap.NewNop(), params.ConnectParameters{
		URL:                     "http://127.0.0.1:9011",
		DataDir:                 dir,
		Group:                   "purge",
		TickInterval:            10 * time.Millisecond,
		ElectionTick:            10,
		HeartbeatTick:           1,
		MaxSizePerMsg:           1024 * 1024,
		MaxInflightMsgs:         256,
		SnapshotIntervalEntries: 1000,
		Insecure:                true,
		Purge:                   params.PurgeParameters{MaxSnapshots: 2, Interval: purgeInterval},
	}, func() (*proposalpb.Snapshot, error) { return &proposalpb.Snapshot{}, nil }, commitC)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, c.Stop(context.Background()))
		close(commitC)
	})

	_, err = c.Bootstrap(t.Context(), nil)
	require.NoError(t, err)
	require.True(t, c.Ready())

	// a file instead of the snapshot directory makes the purge fail to list it
	snapDir := filepath.Join(dir, "snap")
	require.NoError(t, os.RemoveAll(snapDir))
	require.NoError(t, os.WriteFile(snapDir, nil, 0o600))

	require.Eventually(t, func() bool { return !c.Ready() }, time.Second, purgeInterval)
}

func TestConsumerDeduplicatesProposals(t *testing.T) {
	commitC := make(chan proposal.EntryCommit, 1)
	c := &consumer{
		logger:           zap.NewNop(),
		tracker:          proposal.NewWriteTracker(),
		appliedProposals: map[string]time.Time{},
		commitC:          commitC,
	}
	c.dedupWindow.Store(int64(defaultDedupWindow))
	var wg sync.WaitGroup

	payload := &proposalpb.Payload{Payload: &proposalpb.Payload_AuxPayload{AuxPayload: &auxpb.Payload{
		Payload: &auxpb.Payload_GetDssMetadata{GetDssMetadata: &auxpb.GetDSSMetadata{}},
	}}}
	newProposal := func(ts time.Time) (proposal.Proposal, []byte) {
		p := proposal.New(timestamp.NewContext(t.Context(), ts), 1, payload)
		data, err := p.Encode()
		require.NoError(t, err)
		return p, data
	}
	requireApplied := func(p proposal.Proposal, data []byte) {
		require.NoError(t, c.submitNormalEntryToStorage(data, &wg))
		commit := <-commitC
		require.Equal(t, p.ID, commit.Prop.ID)
		commit.Done <- proposal.Result{}
		wg.Wait()
	}
	requireRefused := func(p proposal.Proposal, data []byte) {
		applied := c.tracker.Track(p.ID)
		require.NoError(t, c.submitNormalEntryToStorage(data, &wg))
		require.Empty(t, commitC)
		res := <-applied
		require.Equal(t, dsserr.Unavailable, stacktrace.GetCode(res.Error))
	}

	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	p1, data1 := newProposal(start)
	requireApplied(p1, data1)

	// A proposal committed twice is applied once.
	require.NoError(t, c.submitNormalEntryToStorage(data1, &wg))
	require.Empty(t, commitC)

	// A proposal older than the window is refused.
	old, oldData := newProposal(start.Add(-defaultDedupWindow - time.Nanosecond))
	requireRefused(old, oldData)

	// A newer proposal prunes the ones out of the window and is applied.
	p2, data2 := newProposal(start.Add(defaultDedupWindow + dedupPruneInterval))
	requireApplied(p2, data2)
	require.NotContains(t, c.appliedProposals, p1.ID)
	require.Contains(t, c.appliedProposals, p2.ID)
	require.Equal(t, p2.Timestamp, c.newestProposal)

	// A pruned proposal committed again is refused, not applied twice.
	requireRefused(p1, data1)
}

func TestConsumerDeduplicatesConfChanges(t *testing.T) {
	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	c := &consumer{
		logger:           zap.NewNop(),
		tracker:          proposal.NewWriteTracker(),
		appliedProposals: map[string]time.Time{"applied": start},
		newestProposal:   start,
	}
	c.dedupWindow.Store(int64(defaultDedupWindow))
	encode := func(id string, ts time.Time) []byte {
		cctx, err := proto.Marshal(&proposalpb.ConfChangeContext{Id: id, Timestamp: timestamppb.New(ts)})
		require.NoError(t, err)
		data, err := proto.Marshal(&raftpb.ConfChangeV2{
			Changes: []*raftpb.ConfChangeSingle{{Type: raftpb.ConfChangeRemoveNode.Enum(), NodeId: new(uint64(2))}},
			Context: cctx,
		})
		require.NoError(t, err)
		return data
	}

	// A config change committed twice is applied once.
	applied := c.tracker.Track("applied")
	require.NoError(t, c.applyConfigChangeV2(encode("applied", start)))
	require.Empty(t, applied)

	// A config change older than the window is refused.
	old := c.tracker.Track("old")
	require.NoError(t, c.applyConfigChangeV2(encode("old", start.Add(-defaultDedupWindow-time.Nanosecond))))
	res := <-old
	require.Equal(t, dsserr.Unavailable, stacktrace.GetCode(res.Error))
}

func TestConsumerSetsDedupWindow(t *testing.T) {
	commitC := make(chan proposal.EntryCommit, 1)
	c := &consumer{
		logger:           zap.NewNop(),
		tracker:          proposal.NewWriteTracker(),
		appliedProposals: map[string]time.Time{},
		commitC:          commitC,
	}
	c.dedupWindow.Store(int64(defaultDedupWindow))
	var wg sync.WaitGroup

	submit := func(ts time.Time, payload *proposalpb.Payload) error {
		p := proposal.New(timestamp.NewContext(t.Context(), ts), 1, payload)
		data, err := p.Encode()
		require.NoError(t, err)
		applied := c.tracker.Track(p.ID)
		require.NoError(t, c.submitNormalEntryToStorage(data, &wg))
		select {
		case commit := <-commitC:
			commit.Done <- proposal.Result{}
			wg.Wait()
		default:
		}
		return (<-applied).Error
	}
	write := func(ts time.Time) error {
		return submit(ts, &proposalpb.Payload{Payload: &proposalpb.Payload_AuxPayload{AuxPayload: &auxpb.Payload{
			Payload: &auxpb.Payload_GetDssMetadata{GetDssMetadata: &auxpb.GetDSSMetadata{}},
		}}})
	}
	setWindow := func(ts time.Time, window time.Duration) {
		require.NoError(t, submit(ts, &proposalpb.Payload{Payload: &proposalpb.Payload_ConsensusPayload{ConsensusPayload: &proposalpb.ConsensusPayload{
			Payload: &proposalpb.ConsensusPayload_SetDedupWindow{SetDedupWindow: &proposalpb.SetDedupWindow{Window: durationpb.New(window)}},
		}}}))
		require.Empty(t, commitC)
		require.Equal(t, window, time.Duration(c.dedupWindow.Load()))
	}

	start := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

	// A proposal older than a shortened window is refused.
	setWindow(start, time.Minute)
	require.Equal(t, dsserr.Unavailable, stacktrace.GetCode(write(start.Add(-time.Minute-time.Second))))
	require.NoError(t, write(start.Add(-30*time.Second)))

	// Lengthening the window keeps refusing the proposals refused with the previous one.
	setWindow(start, 10*time.Minute)
	require.Equal(t, dsserr.Unavailable, stacktrace.GetCode(write(start.Add(-2*time.Minute))))

	// Newer proposals then accept older ones within the lengthened window.
	later := start.Add(12 * time.Minute)
	require.NoError(t, write(later))
	require.NoError(t, write(later.Add(-9*time.Minute)))
	require.Equal(t, dsserr.Unavailable, stacktrace.GetCode(write(later.Add(-11*time.Minute))))
}
