// Package cluster runs a cluster of DSS nodes using the raft store in local Docker containers.
package cluster

import (
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

const (
	image       = "interuss-local/dss"
	network     = "raft-system"
	waitTimeout = 30 * time.Second
)

var raftGroups = []string{"aux", "rid", "scd"}

// Cluster is a set of DSS nodes, numbered from 1.
type Cluster struct {
	// nodes are the names of the containers.
	nodes []string
	// urls are the values of --raft_peer_url of the nodes.
	urls []string
	// destroyed are the nodes whose container was deleted.
	destroyed []int
	// initialIDs are the IDs of each node when it was started for the first time, by node and by Raft group.
	initialIDs map[int]map[string]string
	// bootstraps are the last bootstraps started by the nodes, by node.
	bootstraps map[int]*bootstrap
	// cas are the CAs, by name.
	cas map[string]*authority
	// expiries are the expiries of the certificates of the nodes, by node.
	expiries map[int]time.Time
}

// New returns a cluster without any node.
func New() *Cluster {
	return &Cluster{
		initialIDs: map[int]map[string]string{},
		bootstraps: map[int]*bootstrap{},
		cas:        map[string]*authority{},
		expiries:   map[int]time.Time{},
	}
}

// CreateNetwork creates the network of the nodes, after removing the cluster left behind by an interrupted run, if any.
func CreateNetwork(ctx context.Context) error {
	if err := Remove(ctx); err != nil {
		return err
	}
	_, err := docker(ctx, "network", "create", network)
	return err
}

// Remove deletes the containers and the network of the cluster, if any.
func Remove(ctx context.Context) error {
	containers, err := docker(ctx, "ps", "-aq", "--filter", "name=^/?raft-system-")
	if err != nil {
		return err
	}
	if ids := strings.Fields(containers); len(ids) > 0 {
		if _, err := docker(ctx, append([]string{"rm", "-f"}, ids...)...); err != nil {
			return err
		}
	}
	_, err = docker(ctx, "network", "rm", "-f", network)
	return err
}

// Form starts size nodes and bootstraps the Raft groups with all of them as voters.
func (c *Cluster) Form(ctx context.Context, size int) error {
	if err := c.StartNodes(ctx, size); err != nil {
		return err
	}
	c.StartBootstrap(ctx, 1, c.Nodes()[1:]...)
	return c.WaitBootstrap(1)
}

// dssctl runs dssctl raft on a node.
func (c *Cluster) dssctl(ctx context.Context, node int, args ...string) (string, error) {
	return docker(ctx, append([]string{"exec", c.nodes[node-1], "dssctl", "raft"}, args...)...)
}

func docker(ctx context.Context, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("docker %s: %w\n%s", strings.Join(args, " "), err, out)
	}
	return string(out), nil
}

// waitFor calls check until it succeeds, and returns its last error after waitTimeout.
func waitFor(ctx context.Context, check func(ctx context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, waitTimeout)
	defer cancel()
	for {
		err := check(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(200 * time.Millisecond):
		}
	}
}
