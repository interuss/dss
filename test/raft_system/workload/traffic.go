package workload

import (
	"context"
	"fmt"
	"maps"
	"math/rand/v2"
	"net/http"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	// writers is the number of clients writing objects at the same time.
	writers = 4
	// pause is the time between two operations of a client.
	pause = 200 * time.Millisecond

	writeTimeout = 30 * time.Second

	heartbeat = "heartbeat"
)

type state int

const (
	// unknown is the state of an object after a write without a definitive answer.
	unknown state = iota
	present
	absent
)

// object is an object written by a client.
type object struct {
	kind  *kind
	id    string
	state state
	// version is empty if unknown.
	version string
}

func (o *object) String() string {
	return o.kind.name + " " + o.id
}

// Traffic is a set of clients writing and reading objects on random nodes until they are stopped.
type Traffic struct {
	client   *Client
	stop     chan struct{}
	stopOnce sync.Once
	clients  sync.WaitGroup

	// mu protects the fields below.
	mu      sync.Mutex
	objects []*object
	// created is the number of acknowledged creations, by kind of object, and of acknowledged heartbeats.
	created map[string]int
	// updates is the rank of each acknowledged version of the object updated by startUpdates.
	updates map[string]int
	// staleReads describes the reads older than an acknowledged write or than a previous read.
	staleReads []string
}

// StartTraffic starts clients writing and reading objects on random nodes.
func (c *Client) StartTraffic(ctx context.Context) *Traffic {
	t := &Traffic{client: c, stop: make(chan struct{}), created: map[string]int{}, updates: map[string]int{}}
	for range writers {
		t.startWriter(ctx)
	}
	t.startUpdates(ctx)
	return t
}

// Stop stops the clients, once their current requests are done.
func (t *Traffic) Stop() {
	t.stopOnce.Do(func() { close(t.stop) })
	t.clients.Wait()
}

// WaitWrites waits until a new object of each kind and a new heartbeat are acknowledged.
func (t *Traffic) WaitWrites(ctx context.Context) error {
	t.mu.Lock()
	before := maps.Clone(t.created)
	t.mu.Unlock()

	names := []string{heartbeat}
	for _, k := range kinds {
		names = append(names, k.name)
	}
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	for {
		t.mu.Lock()
		names = slices.DeleteFunc(names, func(name string) bool { return t.created[name] > before[name] })
		t.mu.Unlock()
		if len(names) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("no acknowledged write of: %q", names)
		case <-time.After(pause):
		}
	}
}

// startClient starts a client calling operation with a random node until the traffic is stopped.
func (t *Traffic) startClient(operation func(node int)) {
	nodes := t.client.cluster.Nodes()
	t.clients.Go(func() {
		for {
			operation(nodes[rand.IntN(len(nodes))])
			select {
			case <-t.stop:
				return
			case <-time.After(pause):
			}
		}
	})
}

// startWriter starts a client creating, updating and deleting its own objects, and sending heartbeats.
func (t *Traffic) startWriter(ctx context.Context) {
	// objects are the objects of this client that can be updated and deleted.
	var objects []*object
	t.startClient(func(node int) {
		operation := rand.IntN(10)
		switch {
		case operation == 0:
			t.sendHeartbeat(ctx, node)
		case operation <= 5 || len(objects) == 0:
			if o := t.create(ctx, node); o.version != "" {
				objects = append(objects, o)
			}
		default:
			i := rand.IntN(len(objects))
			if operation <= 7 {
				t.update(ctx, node, objects[i])
			} else {
				t.delete(ctx, node, objects[i])
			}
			if objects[i].version == "" {
				objects = slices.Delete(objects, i, i+1)
			}
		}
	})
}

func (t *Traffic) sendHeartbeat(ctx context.Context, node int) {
	path := "/aux/v1/pool/dss_instances/heartbeat?source=raft_system&timestamp=" + url.QueryEscape(time.Now().UTC().Format(time.RFC3339Nano))
	status, _, err := t.client.cluster.Do(ctx, node, http.MethodPut, path, t.client.token, nil)
	if err == nil && acknowledged(status) {
		t.mu.Lock()
		t.created[heartbeat]++
		t.mu.Unlock()
	}
}

func (t *Traffic) create(ctx context.Context, node int) *object {
	o := &object{kind: kinds[rand.IntN(len(kinds))], id: uuid.NewString()}
	status, response, err := t.client.put(ctx, node, o.kind, o.id, "")
	switch {
	case err == nil && acknowledged(status):
		o.state = present
		o.version, _ = o.kind.version(response)
	case err == nil && rejected(status):
		o.state = absent
	}

	t.mu.Lock()
	t.objects = append(t.objects, o)
	if o.state == present {
		t.created[o.kind.name]++
	}
	t.mu.Unlock()

	if o.state == present {
		t.readBack(ctx, node, o, http.StatusNotFound)
	}
	return o
}

func (t *Traffic) update(ctx context.Context, node int, o *object) {
	status, response, err := t.client.put(ctx, node, o.kind, o.id, o.version)
	switch {
	case err == nil && acknowledged(status):
		o.version, _ = o.kind.version(response)
	case err != nil || !rejected(status):
		o.version = ""
	}
}

func (t *Traffic) delete(ctx context.Context, node int, o *object) {
	status, _, err := t.client.delete(ctx, node, o.kind, o.id, o.version)
	switch {
	case err == nil && acknowledged(status):
		o.state, o.version = absent, ""
		t.readBack(ctx, node, o, http.StatusOK)
	case err != nil || !rejected(status):
		o.state, o.version = unknown, ""
	}
}

// readBack reads an object on another node than the one that acknowledged its last write. The read is stale if its status is stale.
func (t *Traffic) readBack(ctx context.Context, writer int, o *object, stale int) {
	nodes := slices.DeleteFunc(t.client.cluster.Nodes(), func(node int) bool { return node == writer })
	if len(nodes) == 0 {
		return
	}
	node := nodes[rand.IntN(len(nodes))]
	status, _, err := t.client.get(ctx, node, o.kind, o.id)
	if err == nil && status == stale {
		t.addStaleRead("node %d answered %d to the read of %s after its last write was acknowledged by node %d", node, status, o, writer)
	}
}

// startUpdates starts a client updating a single subscription, and another one checking that its versions are read in order.
func (t *Traffic) startUpdates(ctx context.Context) {
	id := uuid.NewString()
	version := ""
	t.startClient(func(node int) {
		if version == "" {
			status, response, err := t.client.get(ctx, node, scdSubscription, id)
			if err == nil && status == http.StatusOK {
				version, _ = scdSubscription.version(response)
			}
		}
		status, response, err := t.client.put(ctx, node, scdSubscription, id, version)
		version = ""
		if err != nil || !acknowledged(status) {
			return
		}
		version, _ = scdSubscription.version(response)
		t.mu.Lock()
		t.updates[version] = len(t.updates)
		t.mu.Unlock()
	})

	latest := 0
	t.startClient(func(node int) {
		status, response, err := t.client.get(ctx, node, scdSubscription, id)
		if err != nil || status != http.StatusOK {
			return
		}
		version, _ := scdSubscription.version(response)
		t.mu.Lock()
		update, ok := t.updates[version]
		t.mu.Unlock()
		if !ok {
			return
		}
		if update < latest {
			t.addStaleRead("node %d answered with update %d of a subscription after update %d was read", node, update, latest)
			return
		}
		latest = update
	})
}

func (t *Traffic) addStaleRead(format string, args ...any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.staleReads = append(t.staleReads, fmt.Sprintf(format, args...))
}

func acknowledged(status int) bool {
	return status >= 200 && status < 300
}

func rejected(status int) bool {
	return status >= 400 && status < 500
}
