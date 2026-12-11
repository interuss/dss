package consensus

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	dsserr "github.com/interuss/dss/pkg/errors"
	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/raftstore/consensus/node"
	"github.com/interuss/dss/pkg/raftstore/consensus/proposal"
	"github.com/interuss/stacktrace"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.etcd.io/etcd/client/pkg/v3/types"
	"go.etcd.io/etcd/server/v3/etcdserver/api/rafthttp"
	"go.etcd.io/raft/v3"
	"go.etcd.io/raft/v3/raftpb"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func TestConsensusSingleNodeLifecycleAndRestart(t *testing.T) {
	dataDir := t.TempDir()
	l, peerURL := startTestListener(t)

	n1 := openTestNodeOnListener(t, l, peerURL, dataDir, 3)

	// Before bootstrap: node is waiting and rejects membership/data requests.
	info, err := n1.consensus.Node()
	require.NoError(t, err)
	assert.Equal(t, node.Waiting, info.State)
	assert.False(t, n1.consensus.Ready())

	_, err = n1.consensus.Members()
	assert.Equal(t, dsserr.NotFound, stacktrace.GetCode(err))

	var leaderRuns atomic.Int32
	leaderStopped := make(chan struct{})
	n1.consensus.RunAsLeader(t.Context(), func(ctx context.Context) {
		leaderRuns.Add(1)
		<-ctx.Done()
		close(leaderStopped)
	})

	membership, err := n1.consensus.Bootstrap(t.Context(), nil)
	require.NoError(t, err)
	assert.Equal(t, info.ID, membership.LeaderID)
	n1.waitReady(t)
	require.Eventually(t, func() bool { return leaderRuns.Load() == 1 }, testReadyTimeout, testPollInterval)

	// Registering RunAsLeader while already leader starts the callback immediately.
	postElectionStopped := make(chan struct{})
	var postElectionRuns atomic.Int32
	n1.consensus.RunAsLeader(t.Context(), func(ctx context.Context) {
		postElectionRuns.Add(1)
		<-ctx.Done()
		close(postElectionStopped)
	})
	require.Eventually(t, func() bool { return postElectionRuns.Load() == 1 }, testReadyTimeout, testPollInterval)

	// Bootstrapping a second time is rejected.
	_, err = n1.consensus.Bootstrap(t.Context(), nil)
	assert.Equal(t, dsserr.AlreadyExists, stacktrace.GetCode(err))

	// Write enough entries to cross SnapshotIntervalEntries (3) and verify linearizable read.
	for i := range 5 {
		n1.put(t, fmt.Sprintf("uss-%d", i), fmt.Sprintf("https://uss-%d.example", i))
	}
	got := n1.readAll(t)
	assert.Len(t, got, 5)
	assert.Equal(t, "https://uss-4.example", got["uss-4"])

	// Cleanly shut down and restart on the same DataDir; leader routines must stop and state + identity must recover from snapshot + WAL.
	require.NoError(t, n1.shutdown(t.Context()))
	<-leaderStopped
	<-postElectionStopped

	n2 := openTestNodeOnListener(t, l, peerURL, dataDir, defaultTestSnapshotInterval)

	restartedInfo, err := n2.consensus.Node()
	require.NoError(t, err)
	assert.Equal(t, info.ID, restartedInfo.ID)
	assert.Equal(t, node.Member, restartedInfo.State)

	n2.waitReady(t)
	assert.Equal(t, got, n2.readAll(t))
}

func TestConsensusBootstrapWithInvalidPeers(t *testing.T) {
	n1 := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
	n2 := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
	member := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
	member.bootstrap(t)

	for name, tc := range map[string]struct {
		peers []string
		code  stacktrace.ErrorCode
	}{
		"own URL":          {[]string{n2.url, n1.url}, dsserr.BadRequest},
		"unreachable peer": {[]string{n2.url, "http://127.0.0.1:1"}, dsserr.Unavailable},
		"member peer":      {[]string{n2.url, member.url}, dsserr.AlreadyExists},
	} {
		_, err := n1.consensus.Bootstrap(t.Context(), tc.peers)
		assert.Equal(t, tc.code, stacktrace.GetCode(err), name)
		for _, n := range []*testNode{n1, n2} {
			info, err := n.consensus.Node()
			require.NoError(t, err)
			assert.Equal(t, node.Waiting, info.State, name)
		}
	}
}

func TestConsensusBootstrapWithPeers(t *testing.T) {
	n1 := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
	n2 := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
	n3 := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)

	membership, err := n1.consensus.Bootstrap(t.Context(), []string{n2.url, n3.url})
	require.NoError(t, err)
	assert.Len(t, membership.Nodes, 3)

	n2.waitReady(t)
	n3.waitReady(t)
	n3.put(t, "k", "v")
	for _, n := range []*testNode{n1, n2, n3} {
		assert.Equal(t, map[string]string{"k": "v"}, n.readAll(t))
		m, err := n.consensus.Members()
		require.NoError(t, err)
		assert.Equal(t, membership.Nodes, m.Nodes)
	}
}

func TestConsensusReplicationAndSnapshotCatchUp(t *testing.T) {
	// The interval allows a single snapshot on n1 before n4 joins, and none after.
	const snapshotInterval = 6
	nodes := startTestCluster(t, 3, snapshotInterval)
	n1, n2, n3 := nodes[0], nodes[1], nodes[2]

	// Write enough entries through leader and follower to trigger a snapshot and compact the log.
	for i := range 6 {
		target := n1
		if i%2 == 1 {
			target = n2
		}
		target.put(t, fmt.Sprintf("k%d", i), fmt.Sprintf("v%d", i))
	}

	// Read via ReadIndex from a follower.
	gotFromFollower := n3.readAll(t)
	assert.Len(t, gotFromFollower, 6)
	assert.Equal(t, "v5", gotFromFollower["k5"])

	// Snapshots are taken in the background: wait for the log to be compacted.
	require.Eventually(t, func() bool {
		return n1.consensus.consumer.snapshotIndex.Load() > 0
	}, testReadyTimeout, testPollInterval)

	// Add a 4th node after compaction so it catches up via snapshot + log replication.
	n4 := startTestNode(t, t.TempDir(), snapshotInterval)
	beforeSnapIdx := n4.consensus.consumer.snapshotIndex.Load()
	n1.addNode(t, n4)
	afterSnapIdx := n4.consensus.consumer.snapshotIndex.Load()
	assert.Equal(t, gotFromFollower, n4.readAll(t))
	assert.Equal(t, n1.consensus.consumer.snapshotIndex.Load(), afterSnapIdx)
	assert.Less(t, beforeSnapIdx, afterSnapIdx)
}

func TestConsensusSelfRemovalAndDataDirReuse(t *testing.T) {
	// TODO: when un-skipping, remove the nolint:unparam on startTestCluster.
	t.Skipf("skipping test as it is flaky due to race condition in consensus, it either hangs or panics: \n%s", `
	=== RUN   TestConsensusSelfRemovalAndDataDirReuse
	2026/12/03 12:13:36 http: panic serving 127.0.0.1:36664: raft: stopped
	goroutine 514 [running]:
	net/http.(*conn).serve.func1()
		/.../go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.4.linux-amd64/src/net/http/server.go:1963 +0xbb
	panic({0x14e10a0?, 0x1771e00?})
		/.../go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.4.linux-amd64/src/runtime/panic.go:859 +0x125
	go.etcd.io/etcd/server/v3/etcdserver/api/rafthttp.(*pipelineHandler).ServeHTTP(0x3c56b5da8000, {0x170bea0, 0x3c56b65284b0}, 0x3c56b634d2c0)
		/.../go/pkg/mod/go.etcd.io/etcd/server/v3@v3.7.4/etcdserver/api/rafthttp/http.go:162 +0xca5
	net/http.(*ServeMux).ServeHTTP(0x3c56b5dde180?, {0x170bea0, 0x3c56b65284b0}, 0x3c56b634d2c0)
		/.../go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.4.linux-amd64/src/net/http/server.go:2927 +0x1cf
	net/http.(*ServeMux).ServeHTTP(0x3c56b5b307c0?, {0x170bea0, 0x3c56b65284b0}, 0x3c56b634d2c0)
		/.../go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.4.linux-amd64/src/net/http/server.go:2927 +0x1cf
	github.com/interuss/dss/pkg/raftstore/transport.(*Listener).ServeHTTP(0x83db60?, {0x170bea0, 0x3c56b65284b0}, 0x3c56b634d2c0)
		/.../dss/pkg/raftstore/transport/listener.go:131 +0x9d
	net/http.serverHandler.ServeHTTP({0x10?}, {0x170bea0?, 0x3c56b65284b0?}, 0x1?)
		/.../go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.4.linux-amd64/src/net/http/server.go:3440 +0x8e
	net/http.(*conn).serve(0x3c56b639eea0, {0x170e170, 0x3c56b5d7f590})
		/.../go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.4.linux-amd64/src/net/http/server.go:2161 +0x6dc
	created by net/http.(*Server).Serve in goroutine 100
		/.../go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.4.linux-amd64/src/net/http/server.go:3608 +0x4fd
    `)

	nodes := startTestCluster(t, 4, defaultTestSnapshotInterval)
	n1, n2, n3, n4 := nodes[0], nodes[1], nodes[2], nodes[3]

	n2Info, err := n2.consensus.Node()
	require.NoError(t, err)
	n3Info, err := n3.consensus.Node()
	require.NoError(t, err)
	n4Info, err := n4.consensus.Node()
	require.NoError(t, err)

	// Remove n4 from the 4-node cluster by proposing self-removal directly on n4.
	require.NoError(t, n4.consensus.RemoveNode(t.Context(), n4Info.ID))

	require.Eventually(t, func() bool {
		info, err := n4.consensus.Node()
		return err == nil && info.State == node.Removed && !n4.consensus.Ready()
	}, testReadyTimeout, testPollInterval)

	// Remaining 3-voter group reflects n4 as Removed and continues serving writes.
	require.Eventually(t, func() bool {
		members, err := n1.consensus.Members()
		return err == nil &&
			members.Nodes[n2Info.ID].State == node.Member &&
			members.Nodes[n3Info.ID].State == node.Member &&
			members.Nodes[n4Info.ID].State == node.Removed
	}, testReadyTimeout, testPollInterval)

	n2.put(t, "after-removal", "ok")
	assert.Equal(t, "ok", n3.readAll(t)["after-removal"])

	// Shutting down n4 after self-removal succeeds cleanly, archives its WAL, and allows starting fresh on the same DataDir.
	require.NoError(t, n4.shutdown(t.Context()))
	assert.DirExists(t, filepath.Join(n4.dataDir, "archive", strconv.FormatUint(n4Info.ID, 10), "wal")) // TODO https://github.com/interuss/dss/issues/2019: potentially flaky test due to shutdown in case of self removal in startRaftUpdatesConsumer

	n4Reopened := startTestNode(t, n4.dataDir, defaultTestSnapshotInterval)
	reopenedInfo, err := n4Reopened.consensus.Node()
	require.NoError(t, err)
	assert.NotEqual(t, n4Info.ID, reopenedInfo.ID)
	assert.Equal(t, node.Waiting, reopenedInfo.State)
	assert.False(t, n4Reopened.consensus.Ready())
}

func TestConsensusLeaderFailover(t *testing.T) {
	nodes := startTestCluster(t, 3, defaultTestSnapshotInterval)
	n1, n2, n3 := nodes[0], nodes[1], nodes[2]

	n1Info, err := n1.consensus.Node()
	require.NoError(t, err)
	n2Info, err := n2.consensus.Node()
	require.NoError(t, err)
	n3Info, err := n3.consensus.Node()
	require.NoError(t, err)

	n1LeaderStopped := make(chan struct{})
	n1.consensus.RunAsLeader(t.Context(), func(ctx context.Context) {
		<-ctx.Done()
		close(n1LeaderStopped)
	})
	var followerLeaderRuns atomic.Int32
	for _, follower := range []*testNode{n2, n3} {
		follower.consensus.RunAsLeader(t.Context(), func(ctx context.Context) {
			followerLeaderRuns.Add(1)
			<-ctx.Done()
		})
	}

	// Ensure n1 is leader
	members, err := n2.consensus.Members()
	require.NoError(t, err)
	require.Equal(t, members.LeaderID, n1Info.ID)

	// Stopping leader n1 cancels its leader routine, elects n2 or n3, starts the new leader's routine, and preserves quorum.
	require.NoError(t, n1.shutdown(t.Context()))
	<-n1LeaderStopped

	require.Eventually(t, func() bool {
		if !n2.consensus.Ready() || !n3.consensus.Ready() {
			return false
		}
		members, err := n2.consensus.Members()
		return err == nil && (members.LeaderID == n2Info.ID || members.LeaderID == n3Info.ID) && members.LeaderID != n1Info.ID
	}, testReadyTimeout, testPollInterval)
	require.Eventually(t, func() bool { return followerLeaderRuns.Load() >= 1 }, testReadyTimeout, testPollInterval)

	n2.put(t, "after-failover", "ok")
	assert.Equal(t, "ok", n3.readAll(t)["after-failover"])
}

func TestConsensusLeaderUngracefulFailover(t *testing.T) {
	nodes := startTestCluster(t, 3, defaultTestSnapshotInterval)
	n1, n2, n3 := nodes[0], nodes[1], nodes[2]

	n1Info, err := n1.consensus.Node()
	require.NoError(t, err)
	n2Info, err := n2.consensus.Node()
	require.NoError(t, err)
	n3Info, err := n3.consensus.Node()
	require.NoError(t, err)

	n1LeaderStopped := make(chan struct{})
	n1.consensus.RunAsLeader(t.Context(), func(ctx context.Context) {
		<-ctx.Done()
		close(n1LeaderStopped)
	})
	var followerLeaderRuns atomic.Int32
	for _, follower := range []*testNode{n2, n3} {
		follower.consensus.RunAsLeader(t.Context(), func(ctx context.Context) {
			followerLeaderRuns.Add(1)
			<-ctx.Done()
		})
	}

	// Ensure n1 is leader and record the current term before disconnecting it.
	members, err := n2.consensus.Members()
	require.NoError(t, err)
	require.Equal(t, n1Info.ID, members.LeaderID)
	termBefore := n2.consensus.node.RaftNode().Status().GetTerm()

	// Disconnect leader n1 from the pool without graceful leadership transfer or Stop.
	n1.consensus.transport.Close()

	// Without quorum (CheckQuorum), n1 steps down, cancels its leader routine, and becomes not ready.
	<-n1LeaderStopped
	require.Eventually(t, func() bool { return !n1.consensus.Ready() }, testReadyTimeout, testPollInterval)

	// Remaining nodes time out, hold a reelection in a higher term, start the new leader's routine, and preserve quorum.
	require.Eventually(t, func() bool {
		if !n2.consensus.Ready() || !n3.consensus.Ready() {
			return false
		}
		members, err := n2.consensus.Members()
		if err != nil {
			return false
		}
		newTerm := n2.consensus.node.RaftNode().Status().GetTerm()
		return (members.LeaderID == n2Info.ID || members.LeaderID == n3Info.ID) &&
			members.LeaderID != n1Info.ID &&
			newTerm > termBefore
	}, testReadyTimeout, testPollInterval)
	require.Eventually(t, func() bool { return followerLeaderRuns.Load() >= 1 }, testReadyTimeout, testPollInterval)

	n2.put(t, "after-ungraceful-failover", "ok")
	assert.Equal(t, "ok", n3.readAll(t)["after-ungraceful-failover"])
}

func TestConsensusTransportErrorAndWALRecovery(t *testing.T) {
	dataDir := t.TempDir()
	l, peerURL := startTestListener(t)

	n1 := openBootstrappedNodeOnListener(t, l, peerURL, dataDir)
	n1.put(t, "before-crash", "present")

	// Simulate a peer rejecting this node as removed (410 Gone), which triggers a fatal rafthttp transport error.
	peer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Server-Version", r.Header.Get("X-Server-Version"))
		w.WriteHeader(http.StatusGone)
	}))
	t.Cleanup(peer.Close)
	n1.consensus.transport.AddPeer(999, peer.URL)
	require.Eventually(t, func() bool { return !n1.consensus.Ready() }, testReadyTimeout, testPollInterval)

	// Stop must succeed cleanly after a transport error.
	require.NoError(t, n1.shutdown(t.Context()))

	// Restarting on the same DataDir recovers committed entries from WAL.
	n2 := openTestNodeOnListener(t, l, peerURL, dataDir, defaultTestSnapshotInterval)
	n2.waitReady(t)
	assert.Equal(t, map[string]string{"before-crash": "present"}, n2.readAll(t))
}

func TestConsensusLearnerPromotionAndDemotion(t *testing.T) {
	nodes := []*testNode{
		startTestNode(t, t.TempDir(), defaultTestSnapshotInterval),
		startTestNode(t, t.TempDir(), defaultTestSnapshotInterval),
		startTestNode(t, t.TempDir(), defaultTestSnapshotInterval),
	}
	bootstrapCluster(t, nodes[0], nodes[1:]...)
	n1, n2 := nodes[0], nodes[1]

	n1Info, err := n1.consensus.Node()
	require.NoError(t, err)
	n2Info, err := n2.consensus.Node()
	require.NoError(t, err)

	// A node added as a learner serves reads and forwards writes.
	n4 := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
	added, err := n1.consensus.AddNode(t.Context(), n4.url, true, false)
	require.NoError(t, err)
	assert.True(t, added.Learner)
	n4.waitReady(t)
	nodes = append(nodes, n4)
	requireRole(t, nodes, added.ID, true)

	n1.put(t, "from-voter", "ok")
	n4.put(t, "from-learner", "ok")
	got := n4.readAll(t)
	assert.Equal(t, "ok", got["from-voter"])
	assert.Equal(t, "ok", got["from-learner"])

	// Promoting it from a follower makes it a voter, and promoting a voter again does nothing.
	require.NoError(t, n2.consensus.Promote(t.Context(), added.ID))
	requireRole(t, nodes, added.ID, false)
	require.NoError(t, n2.consensus.Promote(t.Context(), added.ID))

	// Demoting the leader makes it a learner and another voter takes over.
	require.NoError(t, n1.consensus.Demote(t.Context(), n1Info.ID))
	requireRole(t, nodes, n1Info.ID, true)
	require.Eventually(t, func() bool {
		members, err := n2.consensus.Members()
		return err == nil && members.LeaderID != raft.None && members.LeaderID != n1Info.ID
	}, testReadyTimeout, testPollInterval)
	n2.put(t, "after-leader-demotion", "ok")
	assert.Equal(t, "ok", n1.readAll(t)["after-leader-demotion"])

	// Demoting a voter is rejected when it would leave fewer than 3 voters, and demoting a learner again does nothing.
	err = n2.consensus.Demote(t.Context(), n2Info.ID)
	assert.Equal(t, dsserr.BadRequest, stacktrace.GetCode(err))
	requireRole(t, nodes, n2Info.ID, false)
	require.NoError(t, n2.consensus.Demote(t.Context(), n1Info.ID))

	// Only a member can promote or demote.
	waiting := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
	err = waiting.consensus.Promote(t.Context(), n1Info.ID)
	assert.Equal(t, dsserr.PreconditionFailed, stacktrace.GetCode(err))
}

func TestConsensusUpdateNodeURL(t *testing.T) {
	const snapshotInterval = 5
	nodes := startTestCluster(t, 3, snapshotInterval)
	n1, n2, n3 := nodes[0], nodes[1], nodes[2]
	n3Info, err := n3.consensus.Node()
	require.NoError(t, err)

	// While n3 is down, the leader compacts its log: n3 needs a snapshot to catch up.
	require.NoError(t, n3.shutdown(t.Context()))
	for i := range 4 * snapshotInterval {
		n1.put(t, fmt.Sprintf("key-%d", i), "ok")
	}
	lastKey := fmt.Sprintf("key-%d", 4*snapshotInterval-1)
	hasLastKey := func(n *testNode) bool {
		n.mu.RLock()
		defer n.mu.RUnlock()
		_, ok := n.kv[lastKey]
		return ok
	}

	// Restarted at a new URL with its data directory, n3 keeps its ID, updates its URL in the group and receives the snapshot.
	l, newURL := startTestListener(t)
	moved := openTestNodeOnListener(t, l, newURL, n3.dataDir, snapshotInterval)
	require.Eventually(t, func() bool {
		for _, n := range []*testNode{n1, n2, moved} {
			members, err := n.consensus.Members()
			if err != nil || members.Nodes[n3Info.ID].URL != newURL {
				return false
			}
		}
		return hasLastKey(moved) && moved.consensus.URLApplied()
	}, testReadyTimeout, testPollInterval)
}

func TestConsensusUpdateNodeURLRejected(t *testing.T) {
	l2, url2 := startTestListener(t)
	n1 := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
	n2 := openTestNodeOnListener(t, l2, url2, t.TempDir(), defaultTestSnapshotInterval)
	n3 := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
	n4 := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
	bootstrapCluster(t, n1, n2, n3, n4)
	n3Info, err := n3.consensus.Node()
	require.NoError(t, err)

	// Restarted at the URL of n2, which is down but still a member, n3 has its update rejected.
	require.NoError(t, n2.shutdown(t.Context()))
	require.NoError(t, n3.shutdown(t.Context()))
	moved := openTestNodeOnListener(t, l2, url2, n3.dataDir, defaultTestSnapshotInterval)
	moved.waitReady(t)
	require.Never(t, func() bool {
		members, err := n1.consensus.Members()
		return err != nil || members.Nodes[n3Info.ID].URL != n3.url
	}, time.Second, testPollInterval)
	assert.False(t, moved.consensus.URLApplied())
}

func TestConsensusLearnerAutoPromotion(t *testing.T) {
	nodes := []*testNode{
		startTestNode(t, t.TempDir(), defaultTestSnapshotInterval),
		startTestNode(t, t.TempDir(), defaultTestSnapshotInterval),
		startTestNode(t, t.TempDir(), defaultTestSnapshotInterval),
	}
	bootstrapCluster(t, nodes[0], nodes[1:]...)
	n1 := nodes[0]

	addLearner := func(autoPromote bool) node.Info {
		t.Helper()
		n := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
		added, err := n1.consensus.AddNode(t.Context(), n.url, true, autoPromote)
		require.NoError(t, err)
		n.waitReady(t)
		nodes = append(nodes, n)
		return added
	}

	// A learner added with auto-promote promotes itself once caught up, which clears its auto-promote flag.
	manual := addLearner(false)
	auto := addLearner(true)
	requireRole(t, nodes, auto.ID, false)
	members, err := n1.consensus.Members()
	require.NoError(t, err)
	assert.False(t, members.Nodes[auto.ID].AutoPromote)
	requireRole(t, nodes, manual.ID, true)

	// A node demoted after its auto-promotion does not promote itself again, while another one is auto-promoted.
	require.NoError(t, n1.consensus.Demote(t.Context(), auto.ID))
	requireRole(t, nodes, auto.ID, true)
	next := addLearner(true)
	requireRole(t, nodes, next.ID, false)
	requireRole(t, nodes, auto.ID, true)
}

func TestConsensusConfChangeRetry(t *testing.T) {
	nodes := startTestCluster(t, 3, defaultTestSnapshotInterval)
	n1, n2, n3 := nodes[0], nodes[1], nodes[2]

	addLearner := func() node.Info {
		t.Helper()
		n := startTestNode(t, t.TempDir(), defaultTestSnapshotInterval)
		added, err := n1.consensus.AddNode(t.Context(), n.url, true, false)
		require.NoError(t, err)
		n.waitReady(t)
		nodes = append(nodes, n)
		return added
	}
	a, b, dup := addLearner(), addLearner(), addLearner()

	// Changes proposed concurrently by different nodes are all applied, the dropped ones being proposed again.
	ctx, cancel := context.WithTimeout(t.Context(), testReadyTimeout)
	defer cancel()
	errC := make(chan error, 2)
	go func() { errC <- n2.consensus.Promote(ctx, a.ID) }()
	go func() { errC <- n3.consensus.Promote(ctx, b.ID) }()
	require.NoError(t, <-errC)
	require.NoError(t, <-errC)
	requireRole(t, nodes, a.ID, false)
	requireRole(t, nodes, b.ID, false)

	// A copy of a config change committed after another change is not applied again.
	ctxBuf, err := proto.Marshal(&proposalpb.ConfChangeContext{Id: "promote-dup", Timestamp: timestamppb.New(time.Now().UTC())})
	require.NoError(t, err)
	promote := &raftpb.ConfChangeV2{
		Changes: []*raftpb.ConfChangeSingle{{Type: raftpb.ConfChangeAddNode.Enum(), NodeId: new(dup.ID)}},
		Context: ctxBuf,
	}
	raftNode := n1.consensus.node.RaftNode()
	n1.put(t, "before-promotion", "ok")
	res, err := n1.consensus.retry[proposal.Result](t.Context(), "promote-dup", func() error {
		return raftNode.ProposeConfChange(t.Context(), promote)
	}, n1.consensus.tracker.Track("promote-dup"))
	require.NoError(t, err)
	require.NoError(t, res.Error)
	requireRole(t, nodes, dup.ID, false)
	require.NoError(t, n1.consensus.Demote(t.Context(), dup.ID))
	n1.put(t, "after-demotion", "ok")
	require.NoError(t, raftNode.ProposeConfChange(t.Context(), promote))
	n1.put(t, "after-copy", "ok")
	members, err := n1.consensus.Members()
	require.NoError(t, err)
	assert.True(t, members.Nodes[dup.ID].Learner)
}

func TestConsensusProcessWhenStoppedOrRemoved(t *testing.T) {
	l, peerURL := startTestListener(t)
	n1 := openBootstrappedNodeOnListener(t, l, peerURL, t.TempDir())
	info, err := n1.consensus.Node()
	require.NoError(t, err)

	postRaftMsg := func(t *testing.T, msg *raftpb.Message) *httptest.ResponseRecorder {
		t.Helper()
		body, err := proto.Marshal(msg)
		require.NoError(t, err)
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, peerURL+rafthttp.RaftPrefix, bytes.NewReader(body))
		req.Header.Set("X-Etcd-Cluster-ID", types.ID(n1.consensus.transport.ClusterID()).String())
		req.Header.Set("X-Server-Version", "3.7.4")
		req.Header.Set("X-Min-Cluster-Version", "3.0.0")
		rec := httptest.NewRecorder()
		l.ServeHTTP(rec, req)
		return rec
	}

	t.Run("wrong target ID returns 400", func(t *testing.T) {
		rec := postRaftMsg(t, &raftpb.Message{
			Type: raftpb.MsgHeartbeat.Enum(),
			From: new(uint64(999)),
			To:   new(info.ID + 1),
		})
		assert.Equal(t, http.StatusBadRequest, rec.Code)
		assert.Contains(t, rec.Body.String(), fmt.Sprintf("received a message for node %d, this node is %d", info.ID+1, info.ID))
	})

	t.Run("removed sender returns 403", func(t *testing.T) {
		n1.consensus.membership.RemoveNode(998)
		rec := postRaftMsg(t, &raftpb.Message{
			Type: raftpb.MsgHeartbeat.Enum(),
			From: new(uint64(998)),
			To:   new(info.ID),
		})
		assert.Equal(t, http.StatusForbidden, rec.Code)
		assert.Contains(t, rec.Body.String(), "the sender was removed from the Raft group")
	})

	t.Run("stopped raft node returns 503", func(t *testing.T) {
		// Simulate an in-flight pipeline POST racing with Raft node shutdown while the handler is still registered.
		n1.consensus.node.RaftNode().Stop()
		rec := postRaftMsg(t, &raftpb.Message{
			Type: raftpb.MsgHeartbeat.Enum(),
			From: new(uint64(999)),
			To:   new(info.ID),
		})
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
		assert.Contains(t, rec.Body.String(), "this node is stopped")
	})

	t.Run("removed node returns 503", func(t *testing.T) {
		n1.consensus.node.SetRemoved()
		rec := postRaftMsg(t, &raftpb.Message{
			Type: raftpb.MsgHeartbeat.Enum(),
			From: new(uint64(999)),
			To:   new(info.ID),
		})
		assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
		assert.Contains(t, rec.Body.String(), "this node was removed from the Raft group")
	})
}

func TestConsensusRetry(t *testing.T) {
	const (
		retryDelay   = time.Second
		tickInterval = 10 * time.Millisecond
	)
	newTestConsensus := func() *Consensus {
		return &Consensus{logger: zap.NewNop(), leaderTracker: newLeaderTracker(), retryDelay: retryDelay, tickInterval: tickInterval}
	}

	t.Run("resends with doubling delay until served", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := newTestConsensus()
			start := time.Now()
			done := make(chan int, 1)
			var sends []time.Duration
			res, err := c.retry[int](t.Context(), "id", func() error {
				sends = append(sends, time.Since(start))
				if len(sends) == 3 {
					done <- 42
				}
				return nil
			}, done)
			require.NoError(t, err)
			require.Equal(t, 42, res)
			require.Equal(t, []time.Duration{0, retryDelay, 3 * retryDelay}, sends)
		})
	})

	t.Run("resends after a tick when dropped", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := newTestConsensus()
			start := time.Now()
			done := make(chan int, 1)
			var sends []time.Duration
			_, err := c.retry[int](t.Context(), "id", func() error {
				sends = append(sends, time.Since(start))
				switch len(sends) {
				case 1, 2:
					return raft.ErrProposalDropped
				case 4:
					done <- 42
				}
				return nil
			}, done)
			require.NoError(t, err)
			require.Equal(t, []time.Duration{0, tickInterval, 2 * tickInterval, 2*tickInterval + retryDelay}, sends)
		})
	})

	t.Run("resends when the leader changes", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := newTestConsensus()
			start := time.Now()
			done := make(chan int, 1)
			var sends []time.Duration
			_, err := c.retry[int](t.Context(), "id", func() error {
				sends = append(sends, time.Since(start))
				if len(sends) == 1 {
					c.leaderTracker.set(2)
				} else {
					done <- 42
				}
				return nil
			}, done)
			require.NoError(t, err)
			require.Equal(t, []time.Duration{0, 0}, sends)
		})
	})

	t.Run("returns send errors", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := newTestConsensus()
			sendErr := errors.New("send failed")
			sends := 0
			_, err := c.retry[int](t.Context(), "id", func() error {
				sends++
				return sendErr
			}, make(chan int))
			require.ErrorIs(t, err, sendErr)
			require.Equal(t, 1, sends)
		})
	})

	t.Run("stops after an hour", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := newTestConsensus()
			start := time.Now()
			_, err := c.retry[int](t.Context(), "id", func() error { return nil }, make(chan int))
			require.Equal(t, dsserr.Unavailable, stacktrace.GetCode(err))
			require.Equal(t, time.Hour, time.Since(start))
		})
	})
}
