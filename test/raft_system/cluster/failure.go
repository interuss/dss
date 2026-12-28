package cluster

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// KillNode kills a node, which has no time to stop properly.
func (c *Cluster) KillNode(ctx context.Context, node int) error {
	_, err := docker(ctx, "kill", c.nodes[node-1])
	return err
}

// Isolate cuts a node from the network of the other nodes.
func (c *Cluster) Isolate(ctx context.Context, node int) error {
	_, err := docker(ctx, "network", "disconnect", network, c.nodes[node-1])
	return err
}

// Reconnect reverts Isolate.
func (c *Cluster) Reconnect(ctx context.Context, node int) error {
	_, err := docker(ctx, "network", "connect", network, c.nodes[node-1])
	return err
}

// Leader returns the leader of a Raft group.
func (c *Cluster) Leader(ctx context.Context, group string) (int, error) {
	var errs []error
	for _, node := range c.Nodes() {
		leader, err := c.knownLeader(ctx, node, group)
		if err == nil {
			return leader, nil
		}
		errs = append(errs, err)
	}
	return 0, errors.Join(errs...)
}

// Follower returns a node that is not the leader of a Raft group.
func (c *Cluster) Follower(ctx context.Context, group string) (int, error) {
	leader, err := c.Leader(ctx, group)
	if err != nil {
		return 0, err
	}
	return slices.DeleteFunc(c.Nodes(), func(node int) bool { return node == leader })[0], nil
}

// WaitOtherLeaders waits until the nodes other than node know a leader other than node in each Raft group, for timeout at most.
func (c *Cluster) WaitOtherLeaders(ctx context.Context, node int, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return waitFor(ctx, func(ctx context.Context) error {
		for _, group := range raftGroups {
			for _, other := range c.Nodes() {
				if other == node {
					continue
				}
				leader, err := c.knownLeader(ctx, other, group)
				if err != nil {
					return err
				}
				if leader == node {
					return fmt.Errorf("%s is still the leader of the %s group for %s", c.nodes[node-1], group, c.nodes[other-1])
				}
			}
		}
		return nil
	})
}

// knownLeader returns the leader of a Raft group known by a node.
func (c *Cluster) knownLeader(ctx context.Context, node int, group string) (int, error) {
	members, err := c.dssctl(ctx, node, "list", "--groups", group)
	if err != nil {
		return 0, err
	}
	row := leaderRow.FindStringSubmatch(members)
	if row == nil {
		return 0, fmt.Errorf("%s knows no leader in the %s group:\n%s", c.nodes[node-1], group, members)
	}
	return slices.Index(c.urls, row[1]) + 1, nil
}
