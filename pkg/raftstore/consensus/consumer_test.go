package consensus

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/raftstore/consensus/proposal"
	"github.com/interuss/dss/pkg/raftstore/params"
	"github.com/interuss/dss/pkg/raftstore/transport"
	"github.com/stretchr/testify/require"
	etcdtransport "go.etcd.io/etcd/client/pkg/v3/transport"
	"go.uber.org/zap"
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
	}, func() func() (*proposalpb.Snapshot, error) {
		return func() (*proposalpb.Snapshot, error) { return &proposalpb.Snapshot{}, nil }
	}, commitC)
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, c.Stop(context.Background()))
		close(commitC)
	})

	_, err = c.Bootstrap(t.Context())
	require.NoError(t, err)
	require.True(t, c.Ready())

	// a file instead of the snapshot directory makes the purge fail to list it
	snapDir := filepath.Join(dir, "snap")
	require.NoError(t, os.RemoveAll(snapDir))
	require.NoError(t, os.WriteFile(snapDir, nil, 0o600))

	require.Eventually(t, func() bool { return !c.Ready() }, time.Second, purgeInterval)
}
