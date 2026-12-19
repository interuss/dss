package consensus

import (
	"context"
	"fmt"
	"maps"
	"sync"
	"testing"
	"time"

	"github.com/interuss/dss/pkg/pb/auxpb"
	auxsnapshotpb "github.com/interuss/dss/pkg/pb/auxpb/snapshotpb"
	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/raftstore/consensus/node"
	"github.com/interuss/dss/pkg/raftstore/consensus/proposal"
	"github.com/interuss/dss/pkg/raftstore/params"
	"github.com/interuss/dss/pkg/raftstore/transport"
	"github.com/interuss/dss/pkg/timestamp"
	"github.com/stretchr/testify/require"
	etcdtransport "go.etcd.io/etcd/client/pkg/v3/transport"
	"go.uber.org/zap"
)

const (
	testReadyTimeout            = 5 * time.Second
	testPollInterval            = 5 * time.Millisecond
	defaultTestSnapshotInterval = uint64(100)
)

// testNode bundles a Consensus instance with an in-memory key-value state machine and its dedicated Raft listener.
type testNode struct {
	consensus *Consensus
	url       string
	dataDir   string

	mu           sync.RWMutex
	kv           map[string]string
	stop         context.CancelFunc
	done         chan struct{}
	shutdownOnce sync.Once
	shutdownErr  error
}

func startTestListener(t *testing.T) (*transport.Listener, string) {
	t.Helper()

	l, err := transport.NewListener(t.Context(), zap.NewNop(), "127.0.0.1:0", etcdtransport.TLSInfo{}, func(err error) {
		t.Errorf("unexpected listener error: %v", err)
	})
	require.NoError(t, err)
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = l.Shutdown(shutdownCtx)
	})

	return l, fmt.Sprintf("http://%s", l.Addr())
}

func startTestNode(t *testing.T, dataDir string, snapshotInterval uint64) *testNode {
	t.Helper()

	l, peerURL := startTestListener(t)
	return openTestNodeOnListener(t, l, peerURL, dataDir, snapshotInterval)
}

func openTestNodeOnListener(t *testing.T, l *transport.Listener, peerURL string, dataDir string, snapshotInterval uint64) *testNode {
	t.Helper()

	// Use context.Background() rather than t.Context(): t.Context() is canceled before t.Cleanup runs,
	// whereas consumeCommits must keep draining unbuffered commitC until consensus.Stop completes.
	appCtx, cancel := context.WithCancel(context.Background())
	commitC := make(chan proposal.EntryCommit)
	n := &testNode{
		url:     peerURL,
		dataDir: dataDir,
		kv:      map[string]string{},
		stop:    cancel,
		done:    make(chan struct{}),
	}

	go func() {
		defer close(n.done)
		n.consumeCommits(appCtx, commitC)
	}()

	connParams := params.ConnectParameters{
		URL:                     peerURL,
		DataDir:                 dataDir,
		ClusterID:               1,
		Group:                   "aux",
		GroupClusterID:          42,
		SnapshotCatchupEntries:  2,
		SnapshotIntervalEntries: snapshotInterval,
		TickInterval:            10 * time.Millisecond,
		ElectionTick:            10,
		HeartbeatTick:           1,
		MaxSizePerMsg:           1024 * 1024,
		MaxInflightMsgs:         64,
		Insecure:                true,
	}

	c, err := newConsensus(t.Context(), zap.NewNop(), connParams, n.snapshot, commitC, l)
	if err != nil {
		cancel()
		<-n.done
		require.NoError(t, err)
	}
	n.consensus = c
	t.Cleanup(func() {
		shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer shutdownCancel()
		_ = n.shutdown(shutdownCtx)
	})
	return n
}

func openBootstrappedNodeOnListener(t *testing.T, l *transport.Listener, peerURL, dataDir string) *testNode {
	t.Helper()

	n := openTestNodeOnListener(t, l, peerURL, dataDir, defaultTestSnapshotInterval)
	n.bootstrap(t)
	return n
}

func bootstrapCluster(t *testing.T, leader *testNode, followers ...*testNode) {
	t.Helper()

	leader.bootstrap(t)
	for _, f := range followers {
		leader.addNode(t, f)
	}
}

func startTestCluster(t *testing.T, count int, snapshotInterval uint64) []*testNode { //nolint:unparam
	t.Helper()
	require.Positive(t, count)

	nodes := make([]*testNode, count)
	for i := range nodes {
		nodes[i] = startTestNode(t, t.TempDir(), snapshotInterval)
	}
	bootstrapCluster(t, nodes[0], nodes[1:]...)
	return nodes
}

func (n *testNode) waitReady(t *testing.T) {
	t.Helper()
	require.Eventually(t, n.consensus.Ready, testReadyTimeout, testPollInterval)
}

func (n *testNode) bootstrap(t *testing.T) {
	t.Helper()
	_, err := n.consensus.Bootstrap(t.Context(), nil)
	require.NoError(t, err)
	n.waitReady(t)
}

func (n *testNode) addNode(t *testing.T, peer *testNode) {
	t.Helper()
	_, err := n.consensus.AddNode(t.Context(), peer.url, AddNodeOptions{})
	require.NoError(t, err)
	peer.waitReady(t)
}

// requireRole waits until every node of nodes has applied that nodeID is a learner or a voter, both in the membership
// and in raft.
func requireRole(t *testing.T, nodes []*testNode, nodeID uint64, learner bool) {
	t.Helper()
	require.Eventually(t, func() bool {
		for _, n := range nodes {
			members, err := n.consensus.Members()
			if err != nil || members.Nodes[nodeID].State != node.Member || members.Nodes[nodeID].Learner != learner {
				return false
			}
			_, isRaftLearner := n.consensus.node.RaftNode().Status().Config.Learners[nodeID]
			if isRaftLearner != learner {
				return false
			}
		}
		return true
	}, testReadyTimeout, testPollInterval)
}

func (n *testNode) shutdown(ctx context.Context) error {
	n.shutdownOnce.Do(func() {
		n.shutdownErr = n.consensus.Stop(ctx)
		n.stop()
		<-n.done
	})
	return n.shutdownErr
}

func (n *testNode) snapshot() func() (*proposalpb.Snapshot, error) {
	n.mu.RLock()
	defer n.mu.RUnlock()

	participants := make([]*auxsnapshotpb.Participant, 0, len(n.kv))
	for k, v := range n.kv {
		participants = append(participants, &auxsnapshotpb.Participant{
			Locality:       k,
			PublicEndpoint: v,
		})
	}
	return func() (*proposalpb.Snapshot, error) {
		return &proposalpb.Snapshot{
			AppSnapshot: &proposalpb.Snapshot_AuxSnapshot{
				AuxSnapshot: &auxsnapshotpb.Snapshot{Participants: participants},
			},
		}, nil
	}
}

func (n *testNode) consumeCommits(ctx context.Context, commitC <-chan proposal.EntryCommit) {
	for {
		select {
		case <-ctx.Done():
			return
		case commit := <-commitC:
			if commit.Snapshot != nil {
				snap := commit.Snapshot.GetAuxSnapshot()
				restored := make(map[string]string, len(snap.GetParticipants()))
				for _, p := range snap.GetParticipants() {
					restored[p.GetLocality()] = p.GetPublicEndpoint()
				}
				n.mu.Lock()
				n.kv = restored
				n.mu.Unlock()
				continue
			}

			switch req := commit.Prop.Payload.GetAuxPayload().GetPayload().(type) {
			case *auxpb.Payload_SaveOwnMetadata:
				n.mu.Lock()
				n.kv[req.SaveOwnMetadata.GetLocality()] = req.SaveOwnMetadata.GetPublicEndpoint()
				n.mu.Unlock()
				commit.Done <- proposal.Result{}
			case *auxpb.Payload_GetDssMetadata:
				n.mu.RLock()
				snapshot := maps.Clone(n.kv)
				n.mu.RUnlock()
				commit.Done <- proposal.Result{Result: snapshot}
			default:
				commit.Done <- proposal.Result{Error: fmt.Errorf("unexpected payload %T", req)}
			}
		}
	}
}

func (n *testNode) put(t *testing.T, key, val string) {
	t.Helper()
	ctx := timestamp.NewContext(t.Context(), time.Now())
	payload := &proposalpb.Payload{
		Payload: &proposalpb.Payload_AuxPayload{
			AuxPayload: &auxpb.Payload{
				Payload: &auxpb.Payload_SaveOwnMetadata{
					SaveOwnMetadata: &auxpb.SaveOwnMetadata{
						Locality:       key,
						PublicEndpoint: val,
					},
				},
			},
		},
	}
	_, err := n.consensus.HandleWritePayload[any](ctx, payload)
	require.NoError(t, err)
}

func (n *testNode) readAll(t *testing.T) map[string]string {
	t.Helper()
	ctx := timestamp.NewContext(t.Context(), time.Now())
	payload := &proposalpb.Payload{
		Payload: &proposalpb.Payload_AuxPayload{
			AuxPayload: &auxpb.Payload{
				Payload: &auxpb.Payload_GetDssMetadata{
					GetDssMetadata: &auxpb.GetDSSMetadata{},
				},
			},
		},
	}
	got, err := n.consensus.HandleReadPayload[map[string]string](ctx, payload)
	require.NoError(t, err)
	return got
}
