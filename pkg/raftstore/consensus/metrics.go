package consensus

import (
	"context"
	"slices"
	"sync/atomic"
	"time"

	"github.com/interuss/dss/pkg/raftstore/consensus/node"
	"github.com/interuss/dss/pkg/raftstore/consensus/proposal"
	"github.com/interuss/dss/pkg/raftstore/consensus/storage"
	"github.com/interuss/stacktrace"
	"go.etcd.io/etcd/client/pkg/v3/types"
	v2stats "go.etcd.io/etcd/server/v3/etcdserver/api/v2stats"
	"go.etcd.io/raft/v3"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

const (
	metricProposalDurationSeconds   = "raft_proposal_duration_seconds"
	metricSnapshotDurationSeconds   = "raft_snapshot_duration_seconds"
	metricTerm                      = "raft_term"
	metricCommitIndex               = "raft_commit_index"
	metricAppliedIndex              = "raft_applied_index"
	metricLeaderID                  = "raft_leader_id"
	metricIsLeader                  = "raft_is_leader"
	metricIsLearner                 = "raft_is_learner"
	metricURLMismatch               = "raft_url_mismatch"
	metricState                     = "raft_state"
	metricSnapshotIndex             = "raft_snapshot_index"
	metricLogEntries                = "raft_log_entries"
	metricProposalsPending          = "raft_proposals_pending"
	metricFollowerLagEntries        = "raft_follower_lag_entries"
	metricPeerLatencySeconds        = "raft_peer_latency_seconds"
	metricPeerLatencyAverageSeconds = "raft_peer_latency_average_seconds"
	metricPeerLatencyStddevSeconds  = "raft_peer_latency_stddev_seconds"
	metricPeerLatencyMinSeconds     = "raft_peer_latency_min_seconds"
	metricPeerLatencyMaxSeconds     = "raft_peer_latency_max_seconds"
	metricPeerSendSuccessTotal      = "raft_peer_send_success_total"
	metricPeerSendFailTotal         = "raft_peer_send_fail_total"
)

var durationBuckets = []float64{0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// metrics manages OpenTelemetry instruments and status observations for a Raft group node.
type metrics struct {
	baseAttrs        []attribute.KeyValue
	registration     metric.Registration
	proposalDuration metric.Float64Histogram
	snapshotDuration metric.Float64Histogram
}

// newMetrics exposes the Raft status of this node as OpenTelemetry instruments.
// Peer metrics are only reported by the leader.
// memberURL returns the URL of a member of the group, or an empty string if it is not one.
func newMetrics(
	group string,
	nodeID uint64,
	nodeURL string,
	memberURL func(uint64) string,
	nodeState *node.NodeState,
	storage *storage.Storage,
	snapshotIndex *atomic.Uint64,
	tracker *proposal.WriteTracker,
	readTracker *proposal.ReadTracker,
	leaderStats *v2stats.LeaderStats,
) (*metrics, error) {
	meter := otel.Meter("raftstore")

	proposalDuration, err := meter.Float64Histogram(metricProposalDurationSeconds, metric.WithExplicitBucketBoundaries(durationBuckets...))
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to create histogram")
	}
	snapshotDuration, err := meter.Float64Histogram(metricSnapshotDurationSeconds, metric.WithExplicitBucketBoundaries(durationBuckets...))
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to create histogram")
	}

	gauges := map[string]metric.Int64ObservableGauge{}
	for _, name := range []string{
		metricTerm, metricCommitIndex, metricAppliedIndex, metricLeaderID, metricIsLeader, metricIsLearner, metricState,
		metricSnapshotIndex, metricLogEntries, metricProposalsPending, metricFollowerLagEntries, metricURLMismatch,
	} {
		gauges[name], err = meter.Int64ObservableGauge(name)
		if err != nil {
			return nil, stacktrace.Propagate(err, "failed to create gauge %s", name)
		}
	}
	latencies := map[string]metric.Float64ObservableGauge{}
	for _, name := range []string{
		metricPeerLatencySeconds, metricPeerLatencyAverageSeconds, metricPeerLatencyStddevSeconds,
		metricPeerLatencyMinSeconds, metricPeerLatencyMaxSeconds,
	} {
		latencies[name], err = meter.Float64ObservableGauge(name)
		if err != nil {
			return nil, stacktrace.Propagate(err, "failed to create gauge %s", name)
		}
	}
	sendSuccess, err := meter.Int64ObservableCounter(metricPeerSendSuccessTotal)
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to create counter")
	}
	sendFail, err := meter.Int64ObservableCounter(metricPeerSendFailTotal)
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to create counter")
	}

	instruments := []metric.Observable{sendSuccess, sendFail}
	for _, g := range gauges {
		instruments = append(instruments, g)
	}
	for _, g := range latencies {
		instruments = append(instruments, g)
	}

	m := &metrics{
		baseAttrs: []attribute.KeyValue{
			attribute.String("group", group),
			attribute.String("url", nodeURL),
		},
		proposalDuration: proposalDuration,
		snapshotDuration: snapshotDuration,
	}

	m.registration, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		attrs := metric.WithAttributes(m.baseAttrs...)

		o.ObserveInt64(gauges[metricSnapshotIndex], int64(snapshotIndex.Load()), attrs)

		firstIndex, err := storage.FirstIndex()
		if err != nil {
			return stacktrace.Propagate(err, "failed to get first index")
		}
		lastIndex, err := storage.LastIndex()
		if err != nil {
			return stacktrace.Propagate(err, "failed to get last index")
		}
		o.ObserveInt64(gauges[metricLogEntries], int64(lastIndex+1-firstIndex), attrs)

		o.ObserveInt64(gauges[metricProposalsPending], int64(tracker.PendingCount()), metric.WithAttributes(m.attributes(attribute.String("type", "write"))...))
		o.ObserveInt64(gauges[metricProposalsPending], int64(readTracker.PendingCount()), metric.WithAttributes(m.attributes(attribute.String("type", "read"))...))

		urlMismatch := int64(0)
		if recordedURL := memberURL(nodeID); recordedURL != "" && recordedURL != nodeURL {
			urlMismatch = 1
		}
		o.ObserveInt64(gauges[metricURLMismatch], urlMismatch, attrs)

		raftNode := nodeState.RaftNode()
		if raftNode == nil {
			// A node found removed at startup has no raft node to report the status of.
			return nil
		}
		status := raftNode.Status()

		o.ObserveInt64(gauges[metricTerm], int64(status.GetTerm()), attrs)
		o.ObserveInt64(gauges[metricCommitIndex], int64(status.GetCommit()), attrs)
		o.ObserveInt64(gauges[metricAppliedIndex], int64(status.Applied), attrs)
		o.ObserveInt64(gauges[metricLeaderID], 1, metric.WithAttributes(m.attributes(attribute.String("leader_url", memberURL(status.Lead)))...))

		isLeader := int64(0)
		if status.RaftState == raft.StateLeader {
			isLeader = 1
		}
		o.ObserveInt64(gauges[metricIsLeader], isLeader, attrs)
		isLearner := int64(0)
		if _, ok := status.Config.Learners[nodeID]; ok {
			isLearner = 1
		}
		o.ObserveInt64(gauges[metricIsLearner], isLearner, attrs)
		o.ObserveInt64(gauges[metricState], 1, metric.WithAttributes(m.attributes(attribute.String("state", status.RaftState.String()))...))

		if status.RaftState != raft.StateLeader {
			return nil
		}

		for id, pr := range status.Progress {
			peerURL := memberURL(id)
			if id == nodeID || peerURL == "" {
				continue
			}
			lag := uint64(0)
			if status.GetCommit() > pr.Match {
				lag = status.GetCommit() - pr.Match
			}
			o.ObserveInt64(gauges[metricFollowerLagEntries], int64(lag), metric.WithAttributes(m.attributes(attribute.String("peer_url", peerURL))...))
		}

		type peerStats struct {
			latency v2stats.LatencyStats
			counts  v2stats.CountsStats
		}
		leaderStats.Lock()
		followers := make(map[string]peerStats, len(leaderStats.Followers))
		for peerID, fs := range leaderStats.Followers {
			fs.Lock()
			followers[peerID] = peerStats{latency: fs.Latency, counts: fs.Counts}
			fs.Unlock()
		}
		leaderStats.Unlock()

		const msToSeconds = 1.0 / 1000.0
		for peerID, fs := range followers {
			id, err := types.IDFromString(peerID)
			if err != nil {
				return stacktrace.Propagate(err, "failed to parse peer ID %s", peerID)
			}
			peerURL := memberURL(uint64(id))
			if peerURL == "" {
				continue
			}
			peerAttrs := metric.WithAttributes(m.attributes(attribute.String("peer_url", peerURL))...)
			o.ObserveFloat64(latencies[metricPeerLatencySeconds], fs.latency.Current*msToSeconds, peerAttrs)
			o.ObserveFloat64(latencies[metricPeerLatencyAverageSeconds], fs.latency.Average*msToSeconds, peerAttrs)
			o.ObserveFloat64(latencies[metricPeerLatencyStddevSeconds], fs.latency.StandardDeviation*msToSeconds, peerAttrs)
			o.ObserveFloat64(latencies[metricPeerLatencyMinSeconds], fs.latency.Minimum*msToSeconds, peerAttrs)
			o.ObserveFloat64(latencies[metricPeerLatencyMaxSeconds], fs.latency.Maximum*msToSeconds, peerAttrs)
			o.ObserveInt64(sendSuccess, int64(fs.counts.Success), peerAttrs)
			o.ObserveInt64(sendFail, int64(fs.counts.Fail), peerAttrs)
		}
		return nil
	}, instruments...)
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to register callback")
	}

	return m, nil
}

func (m *metrics) attributes(extra ...attribute.KeyValue) []attribute.KeyValue {
	return slices.Concat(m.baseAttrs, extra)
}

func (m *metrics) recordProposal(ctx context.Context, start time.Time, proposalType string) {
	m.proposalDuration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(m.attributes(attribute.String("type", proposalType))...))
}

func (m *metrics) recordSnapshot(ctx context.Context, start time.Time) {
	m.snapshotDuration.Record(ctx, time.Since(start).Seconds(), metric.WithAttributes(m.baseAttrs...))
}

func (m *metrics) unregister() error {
	return m.registration.Unregister()
}
