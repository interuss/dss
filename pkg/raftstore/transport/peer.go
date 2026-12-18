package transport

import (
	"context"
	"errors"
	"net/http"

	"connectrpc.com/connect"
	dsserr "github.com/interuss/dss/pkg/errors"
	proposalpb "github.com/interuss/dss/pkg/pb/raftpb"
	"github.com/interuss/dss/pkg/pb/raftpb/raftpbconnect"
	"github.com/interuss/dss/pkg/raftstore/consensus/node"
	"github.com/interuss/stacktrace"
	etcdtransport "go.etcd.io/etcd/client/pkg/v3/transport"
	"go.etcd.io/etcd/client/pkg/v3/types"
	"go.etcd.io/etcd/server/v3/etcdserver/api/rafthttp"
	"go.uber.org/zap"
)

var nodeStatesToProto = map[node.State]proposalpb.NodeState{
	node.Waiting: proposalpb.NodeState_NODE_STATE_WAITING,
	node.Member:  proposalpb.NodeState_NODE_STATE_MEMBER,
	node.Removed: proposalpb.NodeState_NODE_STATE_REMOVED,
}

var nodeStatesFromProto = map[proposalpb.NodeState]node.State{
	proposalpb.NodeState_NODE_STATE_WAITING: node.Waiting,
	proposalpb.NodeState_NODE_STATE_MEMBER:  node.Member,
	proposalpb.NodeState_NODE_STATE_REMOVED: node.Removed,
}

// peerEndpoint serves the PeerService of this node in a group, and calls the PeerService of the other nodes of the group.
type peerEndpoint struct {
	logger    *zap.Logger
	clusterID types.ID
	// describe returns the description of this node in the group.
	describe func() (node.Self, error)
	client   *http.Client
	// clusterIDHeader sets the cluster ID of the group on the requests, so that the Listener routes them to the group.
	clusterIDHeader connect.ClientOption
}

func newPeerEndpoint(logger *zap.Logger, clusterID types.ID, tlsInfo etcdtransport.TLSInfo, describe func() (node.Self, error)) (*peerEndpoint, error) {
	roundTripper, err := rafthttp.NewRoundTripper(tlsInfo, 0)
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to create the client to other nodes")
	}
	return &peerEndpoint{
		logger:    logger,
		clusterID: clusterID,
		describe:  describe,
		client:    &http.Client{Transport: roundTripper},
		clusterIDHeader: connect.WithInterceptors(connect.UnaryInterceptorFunc(func(next connect.UnaryFunc) connect.UnaryFunc {
			return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
				req.Header().Set("X-Etcd-Cluster-ID", clusterID.String())
				return next(ctx, req)
			}
		})),
	}, nil
}

// handler serves the PeerService of this node, and the Raft transport behind raftHandler on every other path.
func (e *peerEndpoint) handler(raftHandler http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(raftpbconnect.NewPeerServiceHandler(e))
	mux.Handle("/", raftHandler)
	return mux
}

// Describe describes this node in the Raft group.
func (e *peerEndpoint) Describe(context.Context, *connect.Request[proposalpb.DescribeRequest]) (*connect.Response[proposalpb.NodeInfo], error) {
	self, err := e.describe()
	if err != nil {
		return nil, connect.NewError(connect.CodeInternal, errors.New("failed to describe this node"))
	}
	return connect.NewResponse(&proposalpb.NodeInfo{Id: self.ID, Url: self.URL, State: nodeStatesToProto[self.State], AppliedIndex: self.AppliedIndex}), nil
}

// fetch reads the description in this Raft group of the node at peerURL, from its Raft listener.
func (e *peerEndpoint) fetch(ctx context.Context, peerURL string) (node.Self, error) {
	if _, err := types.NewURLs([]string{peerURL}); err != nil {
		return node.Self{}, stacktrace.NewErrorWithCode(dsserr.BadRequest, "invalid URL %q: %v", peerURL, err)
	}

	resp, err := raftpbconnect.NewPeerServiceClient(e.client, peerURL, e.clusterIDHeader).Describe(ctx, connect.NewRequest(&proposalpb.DescribeRequest{}))
	if err != nil {
		if connect.CodeOf(err) == connect.CodeFailedPrecondition {
			return node.Self{}, stacktrace.NewErrorWithCode(dsserr.AlreadyExists, "the node at %s does not run this Raft group in this cluster", peerURL)
		}
		return node.Self{}, stacktrace.PropagateWithCode(err, dsserr.Unavailable, "failed to reach the node at %s", peerURL)
	}
	return node.Self{
		ID:           resp.Msg.GetId(),
		URL:          resp.Msg.GetUrl(),
		State:        nodeStatesFromProto[resp.Msg.GetState()],
		AppliedIndex: resp.Msg.GetAppliedIndex(),
	}, nil
}

// close releases the connections of the client to the other nodes.
func (e *peerEndpoint) close() {
	e.client.CloseIdleConnections()
}
