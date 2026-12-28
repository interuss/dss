package cluster

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
)

// bootstrap is a dssctl raft bootstrap command running in the background.
type bootstrap struct {
	// done is closed when the command ends. err is set before that.
	done chan struct{}
	err  error
}

// StartBootstrap makes a node start bootstrapping the Raft groups, with peers as the other initial voters.
func (c *Cluster) StartBootstrap(ctx context.Context, node int, peers ...int) {
	var urls []string
	for _, peer := range peers {
		urls = append(urls, peerURL(c.nodes[peer-1]))
	}
	c.startBootstrap(ctx, node, "--peers", strings.Join(urls, ","))
}

// StartBootstrapWithIP makes a node start bootstrapping the Raft groups with peer, designated by its IP address instead of its name.
func (c *Cluster) StartBootstrapWithIP(ctx context.Context, node, peer int) error {
	ip, err := docker(ctx, "inspect", "-f", "{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}", c.nodes[peer-1])
	if err != nil {
		return err
	}
	c.startBootstrap(ctx, node, "--peers", peerURL(strings.TrimSpace(ip)))
	return nil
}

// StartGroupBootstrap makes a node start bootstrapping a single Raft group.
func (c *Cluster) StartGroupBootstrap(ctx context.Context, node int, group string) {
	c.startBootstrap(ctx, node, "--groups", group)
}

func (c *Cluster) startBootstrap(ctx context.Context, node int, args ...string) {
	args = append([]string{"exec", c.nodes[node-1], "dssctl", "raft", "bootstrap"}, args...)
	b := &bootstrap{done: make(chan struct{})}
	c.bootstraps[node] = b
	go func() {
		defer close(b.done)
		_, b.err = docker(ctx, args...)
	}()
}

// WaitBootstrap waits for the end of the last bootstrap started by a node and returns its error.
func (c *Cluster) WaitBootstrap(node int) error {
	b := c.bootstraps[node]
	<-b.done
	return b.err
}

// CheckBootstrapFailed returns an error unless the last bootstrap started by a node failed in every Raft group with a message containing reason.
func (c *Cluster) CheckBootstrapFailed(node int, reason string) error {
	err := c.WaitBootstrap(node)
	if err == nil {
		return fmt.Errorf("the bootstrap of %s succeeded", c.nodes[node-1])
	}
	if count := strings.Count(err.Error(), reason); count != len(raftGroups) {
		return fmt.Errorf("the bootstrap failed with %q in %d Raft groups out of %d: %w", reason, count, len(raftGroups), err)
	}
	return nil
}

// CheckSuccessfulBootstraps returns an error unless the last bootstraps of exactly count nodes succeeded.
func (c *Cluster) CheckSuccessfulBootstraps(count int) error {
	var errs []error
	for _, node := range slices.Sorted(maps.Keys(c.bootstraps)) {
		if err := c.WaitBootstrap(node); err != nil {
			errs = append(errs, err)
		}
	}
	if succeeded := len(c.bootstraps) - len(errs); succeeded != count {
		return fmt.Errorf("%d bootstraps succeeded instead of %d\n%w", succeeded, count, errors.Join(errs...))
	}
	return nil
}
