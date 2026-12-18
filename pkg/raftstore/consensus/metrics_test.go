package consensus

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/interuss/dss/pkg/raftstore/consensus/node"
	"github.com/interuss/dss/pkg/raftstore/consensus/proposal"
	"github.com/interuss/dss/pkg/raftstore/consensus/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.etcd.io/etcd/client/pkg/v3/types"
	v2stats "go.etcd.io/etcd/server/v3/etcdserver/api/v2stats"
	"go.etcd.io/raft/v3"
	"go.etcd.io/raft/v3/raftpb"
	rafttracker "go.etcd.io/raft/v3/tracker"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.uber.org/zap"
)

type stubRaftNode struct {
	raft.Node
	mu     sync.Mutex
	status raft.Status
}

func (s *stubRaftNode) setStatus(st raft.Status) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status = st
}

func (s *stubRaftNode) Status() raft.Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func installTestMeterReader(t *testing.T) *sdkmetric.ManualReader {
	t.Helper()

	prevProvider := otel.GetMeterProvider()
	reader := sdkmetric.NewManualReader()
	provider := sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader))
	otel.SetMeterProvider(provider)
	t.Cleanup(func() {
		otel.SetMeterProvider(prevProvider)
		_ = provider.Shutdown(context.Background())
	})
	return reader
}

func collectMetricsByName(t *testing.T, reader *sdkmetric.ManualReader) map[string]metricdata.Metrics {
	t.Helper()

	var rm metricdata.ResourceMetrics
	require.NoError(t, reader.Collect(t.Context(), &rm))

	out := map[string]metricdata.Metrics{}
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			out[m.Name] = m
		}
	}
	return out
}

func hasAttributes(set attribute.Set, expected map[string]string) bool {
	for k, v := range expected {
		got, ok := set.Value(attribute.Key(k))
		if !ok || got.AsString() != v {
			return false
		}
	}
	return true
}

func findInt64DataPoint(t *testing.T, collected map[string]metricdata.Metrics, name string, attrs map[string]string) (int64, bool) {
	t.Helper()

	m, ok := collected[name]
	if !ok {
		return 0, false
	}
	switch d := m.Data.(type) {
	case metricdata.Gauge[int64]:
		for _, dp := range d.DataPoints {
			if hasAttributes(dp.Attributes, attrs) {
				return dp.Value, true
			}
		}
	case metricdata.Sum[int64]:
		for _, dp := range d.DataPoints {
			if hasAttributes(dp.Attributes, attrs) {
				return dp.Value, true
			}
		}
	default:
		t.Fatalf("unexpected data type %T for %s", m.Data, name)
	}
	return 0, false
}

func findFloat64DataPoint(t *testing.T, collected map[string]metricdata.Metrics, name string, attrs map[string]string) (float64, bool) {
	t.Helper()

	m, ok := collected[name]
	if !ok {
		return 0, false
	}
	g, ok := m.Data.(metricdata.Gauge[float64])
	require.True(t, ok, "unexpected data type %T for %s", m.Data, name)
	for _, dp := range g.DataPoints {
		if hasAttributes(dp.Attributes, attrs) {
			return dp.Value, true
		}
	}
	return 0, false
}

func findHistogramDataPoint(t *testing.T, collected map[string]metricdata.Metrics, name string, attrs map[string]string) (metricdata.HistogramDataPoint[float64], bool) {
	t.Helper()

	m, ok := collected[name]
	if !ok {
		return metricdata.HistogramDataPoint[float64]{}, false
	}
	h, ok := m.Data.(metricdata.Histogram[float64])
	require.True(t, ok, "unexpected data type %T for %s", m.Data, name)
	for _, dp := range h.DataPoints {
		if hasAttributes(dp.Attributes, attrs) {
			return dp, true
		}
	}
	return metricdata.HistogramDataPoint[float64]{}, false
}

func requireInt64Metric(t *testing.T, collected map[string]metricdata.Metrics, name string, attrs map[string]string, want int64) {
	t.Helper()
	got, ok := findInt64DataPoint(t, collected, name, attrs)
	require.True(t, ok, "missing data point for %s with %v", name, attrs)
	assert.Equal(t, want, got)
}

func requireFloat64Metric(t *testing.T, collected map[string]metricdata.Metrics, name string, attrs map[string]string, want float64) {
	t.Helper()
	got, ok := findFloat64DataPoint(t, collected, name, attrs)
	require.True(t, ok, "missing data point for %s with %v", name, attrs)
	assert.InDelta(t, want, got, 1e-9)
}

func assertNoDataPoints(t *testing.T, collected map[string]metricdata.Metrics, names ...string) {
	t.Helper()
	for _, name := range names {
		m, ok := collected[name]
		if !ok {
			continue
		}
		switch d := m.Data.(type) {
		case metricdata.Gauge[int64]:
			assert.Empty(t, d.DataPoints, "%s should have no data points", name)
		case metricdata.Gauge[float64]:
			assert.Empty(t, d.DataPoints, "%s should have no data points", name)
		case metricdata.Sum[int64]:
			assert.Empty(t, d.DataPoints, "%s should have no data points", name)
		default:
			t.Fatalf("unexpected data type %T for %s", m.Data, name)
		}
	}
}

func TestMetrics(t *testing.T) {
	reader := installTestMeterReader(t)

	const (
		group         = "aux"
		nodeID        = uint64(0x1a)
		peerLaggingID = uint64(0x2b)
		peerAheadID   = uint64(0x3c)
		removedPeerID = uint64(0x4d)
	)
	baseAttrs := map[string]string{
		"group": group,
		"url":   "http://node-1a",
	}
	memberURLs := map[uint64]string{
		nodeID:        "http://node-1a",
		peerLaggingID: "http://node-2b",
		peerAheadID:   "http://node-3c",
	}

	nodeState := node.NewNodeState()
	memStorage := raft.NewMemoryStorage()
	require.NoError(t, memStorage.Append([]*raftpb.Entry{
		{Index: new(uint64(1)), Term: new(uint64(1))},
		{Index: new(uint64(2)), Term: new(uint64(1))},
		{Index: new(uint64(3)), Term: new(uint64(1))},
	}))
	store := &storage.Storage{MemoryStorage: memStorage}

	var snapshotIndex atomic.Uint64
	snapshotIndex.Store(12)

	tracker := proposal.NewWriteTracker()
	tracker.Track("w1")
	tracker.Track("w2")

	readTracker := proposal.NewReadTracker()
	readTracker.Track("r1")

	leaderStats := v2stats.NewLeaderStats(zap.NewNop(), types.ID(nodeID).String())

	m, err := newMetrics(group, nodeID, memberURLs[nodeID], func(id uint64) string { return memberURLs[id] }, nodeState, store, &snapshotIndex, tracker, readTracker, leaderStats)
	require.NoError(t, err)
	t.Cleanup(func() { _ = m.unregister() })

	// 1. Waiting: RaftNode() == nil reports storage and pending gauges only.
	waitingMetrics := collectMetricsByName(t, reader)
	requireInt64Metric(t, waitingMetrics, metricSnapshotIndex, baseAttrs, 12)
	requireInt64Metric(t, waitingMetrics, metricLogEntries, baseAttrs, 3)
	requireInt64Metric(t, waitingMetrics, metricProposalsPending, map[string]string{"group": group, "url": "http://node-1a", "type": "write"}, 2)
	requireInt64Metric(t, waitingMetrics, metricProposalsPending, map[string]string{"group": group, "url": "http://node-1a", "type": "read"}, 1)
	requireInt64Metric(t, waitingMetrics, metricURLMismatch, baseAttrs, 0)

	// The URL recorded in the membership differs from the URL of this node.
	memberURLs[nodeID] = "http://old-node-1a"
	requireInt64Metric(t, collectMetricsByName(t, reader), metricURLMismatch, baseAttrs, 1)
	memberURLs[nodeID] = "http://node-1a"
	assertNoDataPoints(t, waitingMetrics,
		metricTerm, metricCommitIndex, metricAppliedIndex, metricLeaderID, metricIsLeader, metricState,
		metricFollowerLagEntries, metricPeerLatencySeconds, metricPeerSendSuccessTotal, metricPeerSendFailTotal,
	)

	// 2. Follower: reports node status gauges, skips leader-only peer metrics.
	stub := &stubRaftNode{
		status: raft.Status{
			BasicStatus: raft.BasicStatus{
				ID:        nodeID,
				HardState: &raftpb.HardState{Term: new(uint64(4)), Commit: new(uint64(9))},
				SoftState: raft.SoftState{Lead: peerLaggingID, RaftState: raft.StateFollower},
				Applied:   8,
			},
		},
	}
	started, state := nodeState.Start(func() raft.Node { return stub })
	require.True(t, started)
	require.Equal(t, node.Member, state)

	followerMetrics := collectMetricsByName(t, reader)
	requireInt64Metric(t, followerMetrics, metricTerm, baseAttrs, 4)
	requireInt64Metric(t, followerMetrics, metricCommitIndex, baseAttrs, 9)
	requireInt64Metric(t, followerMetrics, metricAppliedIndex, baseAttrs, 8)
	requireInt64Metric(t, followerMetrics, metricIsLeader, baseAttrs, 0)
	requireInt64Metric(t, followerMetrics, metricLeaderID, map[string]string{"group": group, "url": "http://node-1a", "leader_url": "http://node-2b"}, 1)
	requireInt64Metric(t, followerMetrics, metricState, map[string]string{"group": group, "url": "http://node-1a", "state": "StateFollower"}, 1)
	assertNoDataPoints(t, followerMetrics,
		metricFollowerLagEntries, metricPeerLatencySeconds, metricPeerSendSuccessTotal, metricPeerSendFailTotal,
	)

	// 3. Leader + histograms: reports all metrics including follower lag, peer stats, and duration histograms.
	stub.setStatus(raft.Status{
		ID:        nodeID,
		HardState: &raftpb.HardState{Term: new(uint64(5)), Commit: new(uint64(10))},
		Lead:      nodeID,
		RaftState: raft.StateLeader,
		Applied:   10,
		Progress: map[uint64]rafttracker.Progress{
			nodeID:        {Match: 10},
			peerLaggingID: {Match: 7},
			peerAheadID:   {Match: 12},
			removedPeerID: {Match: 1},
		},
	})
	fs := leaderStats.Follower(types.ID(peerLaggingID).String())
	fs.Lock()
	fs.Latency = v2stats.LatencyStats{
		Current:           25,
		Average:           30,
		StandardDeviation: 5,
		Minimum:           20,
		Maximum:           40,
	}
	fs.Counts = v2stats.CountsStats{Success: 7, Fail: 2}
	fs.Unlock()

	m.recordProposal(t.Context(), time.Now().Add(-15*time.Millisecond), "write")
	m.recordSnapshot(t.Context(), time.Now().Add(-25*time.Millisecond))

	leaderMetrics := collectMetricsByName(t, reader)
	requireInt64Metric(t, leaderMetrics, metricTerm, baseAttrs, 5)
	requireInt64Metric(t, leaderMetrics, metricCommitIndex, baseAttrs, 10)
	requireInt64Metric(t, leaderMetrics, metricAppliedIndex, baseAttrs, 10)
	requireInt64Metric(t, leaderMetrics, metricIsLeader, baseAttrs, 1)
	requireInt64Metric(t, leaderMetrics, metricLeaderID, map[string]string{"group": group, "url": "http://node-1a", "leader_url": "http://node-1a"}, 1)
	requireInt64Metric(t, leaderMetrics, metricState, map[string]string{"group": group, "url": "http://node-1a", "state": "StateLeader"}, 1)

	requireInt64Metric(t, leaderMetrics, metricFollowerLagEntries, map[string]string{"group": group, "url": "http://node-1a", "peer_url": "http://node-2b"}, 3)
	requireInt64Metric(t, leaderMetrics, metricFollowerLagEntries, map[string]string{"group": group, "url": "http://node-1a", "peer_url": "http://node-3c"}, 0)
	_, hasSelfLag := findInt64DataPoint(t, leaderMetrics, metricFollowerLagEntries, map[string]string{"peer_url": "http://node-1a"})
	assert.False(t, hasSelfLag)

	peerAttrs := map[string]string{"group": group, "url": "http://node-1a", "peer_url": "http://node-2b"}
	requireFloat64Metric(t, leaderMetrics, metricPeerLatencySeconds, peerAttrs, 0.025)
	requireFloat64Metric(t, leaderMetrics, metricPeerLatencyAverageSeconds, peerAttrs, 0.03)
	requireFloat64Metric(t, leaderMetrics, metricPeerLatencyStddevSeconds, peerAttrs, 0.005)
	requireFloat64Metric(t, leaderMetrics, metricPeerLatencyMinSeconds, peerAttrs, 0.02)
	requireFloat64Metric(t, leaderMetrics, metricPeerLatencyMaxSeconds, peerAttrs, 0.04)
	requireInt64Metric(t, leaderMetrics, metricPeerSendSuccessTotal, peerAttrs, 7)
	requireInt64Metric(t, leaderMetrics, metricPeerSendFailTotal, peerAttrs, 2)

	proposalDP, ok := findHistogramDataPoint(t, leaderMetrics, metricProposalDurationSeconds, map[string]string{"group": group, "url": "http://node-1a", "type": "write"})
	require.True(t, ok)
	assert.Equal(t, uint64(1), proposalDP.Count)
	assert.Positive(t, proposalDP.Sum)

	snapshotDP, ok := findHistogramDataPoint(t, leaderMetrics, metricSnapshotDurationSeconds, baseAttrs)
	require.True(t, ok)
	assert.Equal(t, uint64(1), snapshotDP.Count)
	assert.Positive(t, snapshotDP.Sum)

	// 4. Unregister: observable callbacks stop reporting gauges.
	require.NoError(t, m.unregister())
	snapshotIndex.Store(99)
	afterUnregister := collectMetricsByName(t, reader)
	assertNoDataPoints(t, afterUnregister, metricSnapshotIndex, metricTerm)
}
