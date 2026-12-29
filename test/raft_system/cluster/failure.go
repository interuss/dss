package cluster

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
)

// Leadership is the leader of a Raft group and its term.
type Leadership struct{ Leader, Term int }

// KillNode kills a node, which has no time to stop properly.
func (c *Cluster) KillNode(ctx context.Context, node int) error {
	_, err := docker(ctx, "kill", c.nodes[node-1])
	return err
}

// Freeze suspends a node, which stops answering without closing its connections.
func (c *Cluster) Freeze(ctx context.Context, node int) error {
	_, err := docker(ctx, "pause", c.nodes[node-1])
	return err
}

// Unfreeze reverts Freeze.
func (c *Cluster) Unfreeze(ctx context.Context, node int) error {
	_, err := docker(ctx, "unpause", c.nodes[node-1])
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

// Demote demotes a node to learner in each Raft group.
func (c *Cluster) Demote(ctx context.Context, node int) error {
	_, err := c.dssctl(ctx, node, "demote", "--url", c.urls[node-1])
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

// Leaderships waits until each Raft group has a leader and returns their leaderships.
func (c *Cluster) Leaderships(ctx context.Context) (map[string]Leadership, error) {
	leaderships := map[string]Leadership{}
	err := waitFor(ctx, func(ctx context.Context) error {
		for _, group := range raftGroups {
			leadership, err := c.leadership(ctx, group)
			if err != nil {
				return err
			}
			leaderships[group] = leadership
		}
		return nil
	})
	return leaderships, err
}

func (c *Cluster) leadership(ctx context.Context, group string) (Leadership, error) {
	leader, err := c.Leader(ctx, group)
	if err != nil {
		return Leadership{}, err
	}
	term, err := c.term(ctx, leader, group)
	return Leadership{Leader: leader, Term: term}, err
}

// CheckLeadershipsKept waits for duration and returns an error unless the leaderships are the ones before, except those of the failed nodes.
func (c *Cluster) CheckLeadershipsKept(ctx context.Context, before map[string]Leadership, failed []int, duration time.Duration) error {
	time.Sleep(duration)
	for group, expected := range before {
		if slices.Contains(failed, expected.Leader) {
			continue
		}
		leadership, err := c.leadership(ctx, group)
		if err != nil {
			return err
		}
		if leadership != expected {
			return fmt.Errorf("the leader of the %s group is %s in term %d instead of %s in term %d",
				group, c.nodes[leadership.Leader-1], leadership.Term, c.nodes[expected.Leader-1], expected.Term)
		}
	}
	return nil
}

// WaitOtherLeaders waits until the nodes other than failed know a leader other than failed in each Raft group, for timeout at most.
func (c *Cluster) WaitOtherLeaders(ctx context.Context, failed []int, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return waitFor(ctx, func(ctx context.Context) error {
		for _, group := range raftGroups {
			for _, node := range c.Nodes() {
				if slices.Contains(failed, node) {
					continue
				}
				leader, err := c.knownLeader(ctx, node, group)
				if err != nil {
					return err
				}
				if slices.Contains(failed, leader) {
					return fmt.Errorf("%s is still the leader of the %s group for %s", c.nodes[leader-1], group, c.nodes[node-1])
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
