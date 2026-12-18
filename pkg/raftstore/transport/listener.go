package transport

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"connectrpc.com/connect"
	"github.com/interuss/dss/pkg/pb/raftpb/raftpbconnect"
	"github.com/interuss/stacktrace"
	etcdtransport "go.etcd.io/etcd/client/pkg/v3/transport"
	"go.etcd.io/etcd/client/pkg/v3/types"
	"go.etcd.io/etcd/server/v3/etcdserver/api/rafthttp"
	"go.uber.org/zap"
)

// Listener serves the transports of all the Raft groups (aux, rid, scd) on a single port.
// Each request is routed to the transport of its group by its X-Etcd-Cluster-ID header, which carries the GroupClusterID.
// Its lifecycle is the one of the process (see StartDefaultListener and StopDefaultListener), independently of the groups registered on it.
type Listener struct {
	logger *zap.Logger
	addr   string
	server *http.Server

	mu sync.RWMutex
	// handlers maps the cluster ID of each Raft group to the handler of its transport.
	handlers map[types.ID]http.Handler
}

var defaultListener *Listener

var connectErrorWriter = connect.NewErrorWriter()

// StartDefaultListener starts serving the transports of the Raft groups on addr, with mutual TLS unless tlsInfo is empty.
// It must be called before any Raft group is created.
// A failure of the server after it started is reported to onError.
func StartDefaultListener(ctx context.Context, logger *zap.Logger, addr string, tlsInfo etcdtransport.TLSInfo, onError func(error)) error {
	if defaultListener != nil {
		return stacktrace.NewError("the Raft listener is already started")
	}

	l, err := NewListener(ctx, logger, addr, tlsInfo, onError)
	if err != nil {
		return err
	}
	defaultListener = l
	return nil
}

// NewListener starts a Raft listener serving on addr, with mutual TLS unless tlsInfo is empty.
// A failure of the server after it started is reported to onError.
func NewListener(ctx context.Context, logger *zap.Logger, addr string, tlsInfo etcdtransport.TLSInfo, onError func(error)) (*Listener, error) {
	ln, err := newListener(ctx, addr, tlsInfo, logger)
	if err != nil {
		return nil, stacktrace.Propagate(err, "failed to listen on %s", addr)
	}
	boundAddr := ln.Addr().String()

	l := &Listener{
		logger:   logger.With(zap.String("address", boundAddr)),
		addr:     boundAddr,
		handlers: map[types.ID]http.Handler{},
	}
	l.server = &http.Server{Handler: l}

	go func() {
		err := l.server.Serve(ln)
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			l.logger.Error("http server error", zap.Error(err))
			onError(err)
		}
	}()

	l.logger.Info("raft listener started")
	return l, nil
}

// Addr returns the address the listener is bound to.
func (l *Listener) Addr() string {
	return l.addr
}

// Shutdown gracefully shuts down the listener.
func (l *Listener) Shutdown(ctx context.Context) error {
	return l.server.Shutdown(ctx)
}

// StopDefaultListener shuts down the listener started by StartDefaultListener.
func StopDefaultListener(ctx context.Context) error {
	l := defaultListener
	defaultListener = nil

	if l == nil {
		return nil
	}
	return l.Shutdown(ctx)
}

func DefaultListener() (*Listener, error) {
	if defaultListener == nil {
		return nil, stacktrace.NewError("the Raft listener is not started")
	}
	return defaultListener, nil
}

// register serves handler for the requests of the Raft group clusterID.
func (l *Listener) register(clusterID types.ID, handler http.Handler) error {
	l.mu.Lock()
	defer l.mu.Unlock()

	if _, ok := l.handlers[clusterID]; ok {
		return stacktrace.NewError("a Raft group with cluster ID %s is already registered on the listener", clusterID)
	}
	l.handlers[clusterID] = handler
	return nil
}

// unregister stops serving the Raft group clusterID.
func (l *Listener) unregister(clusterID types.ID) {
	l.mu.Lock()
	defer l.mu.Unlock()

	delete(l.handlers, clusterID)
}

func (l *Listener) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	handler, err := l.route(r)
	if err != nil {
		// %#s formats the error on a single line, without the stack.
		msg := fmt.Sprintf("%#s", err)
		// A PeerService client only understands Connect errors.
		if strings.HasPrefix(r.URL.Path, "/"+raftpbconnect.PeerServiceName+"/") {
			if err := connectErrorWriter.Write(w, r, connect.NewError(connect.CodeFailedPrecondition, errors.New(msg))); err != nil {
				l.logger.Warn("failed to send the error to the peer", zap.String("path", r.URL.Path), zap.String("reason", msg), zap.Error(err))
			}
			return
		}
		http.Error(w, msg, http.StatusPreconditionFailed)
		return
	}
	handler.ServeHTTP(w, r)
}

// route returns the handler of the group the request is addressed to.
func (l *Listener) route(r *http.Request) (http.Handler, error) {
	l.mu.RLock()
	defer l.mu.RUnlock()

	// Probing requests carry no cluster ID, any group can answer them.
	if r.URL.Path == rafthttp.ProbingPrefix {
		for _, h := range l.handlers {
			return h, nil
		}
		return nil, stacktrace.NewError("no Raft group is registered")
	}

	header := r.Header.Get("X-Etcd-Cluster-ID")
	clusterID, err := types.IDFromString(header)
	if err != nil {
		return nil, stacktrace.Propagate(rafthttp.ErrClusterIDMismatch, "invalid cluster ID %q", header)
	}
	h, ok := l.handlers[clusterID]
	if !ok {
		return nil, stacktrace.Propagate(rafthttp.ErrClusterIDMismatch, "no Raft group with cluster ID %s", clusterID)
	}
	return h, nil
}
