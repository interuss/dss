package cluster

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	// leaderRow matches the row of the leader in the output of dssctl raft list and captures its URL.
	leaderRow = regexp.MustCompile(`(http\S+) +leader`)
	// voterRow matches the row of a voter, which can be the leader, in the output of dssctl raft list and captures its URL.
	voterRow = regexp.MustCompile(`(?m)(http\S+) +(?:leader|voter)$`)
)

// CheckState returns an error unless a node is in state in each Raft group.
func (c *Cluster) CheckState(ctx context.Context, node int, state string) error {
	states, err := c.dssctl(ctx, node, "node")
	if err != nil {
		return err
	}
	for _, group := range raftGroups {
		if !strings.Contains(states, group+": "+state+" ") {
			return fmt.Errorf("%s is not %s in the %s group:\n%s", c.nodes[node-1], state, group, states)
		}
	}
	return nil
}

// CheckStateCount returns an error unless exactly count nodes are in state in each Raft group.
func (c *Cluster) CheckStateCount(ctx context.Context, count int, state string) error {
	var errs []error
	for _, node := range c.Nodes() {
		if err := c.CheckState(ctx, node, state); err != nil {
			errs = append(errs, err)
		}
	}
	if found := len(c.nodes) - len(errs); found != count {
		return fmt.Errorf("%d nodes are %s in each Raft group instead of %d\n%w", found, state, count, errors.Join(errs...))
	}
	return nil
}

// CheckVoters returns an error unless, in each Raft group, nodes know the same count voters.
func (c *Cluster) CheckVoters(ctx context.Context, count int, nodes ...int) error {
	for _, group := range raftGroups {
		var expected []string
		for _, node := range nodes {
			members, err := c.dssctl(ctx, node, "list", "--groups", group)
			if err != nil {
				return err
			}
			var voters []string
			for _, row := range voterRow.FindAllStringSubmatch(members, -1) {
				voters = append(voters, row[1])
			}
			if len(voters) != count {
				return fmt.Errorf("%s knows %d voters in the %s group instead of %d:\n%s", c.nodes[node-1], len(voters), group, count, members)
			}
			if expected == nil {
				expected = voters
			}
			if !slices.Equal(voters, expected) {
				return fmt.Errorf("the voters of the %s group are %v for %s, but %v for %s", group, expected, c.nodes[nodes[0]-1], voters, c.nodes[node-1])
			}
		}
	}
	return nil
}

// CheckSameLeader returns an error unless, in each Raft group, all the nodes know the same leader.
func (c *Cluster) CheckSameLeader(ctx context.Context) error {
	for _, group := range raftGroups {
		var leader string
		for _, node := range c.Nodes() {
			members, err := c.dssctl(ctx, node, "list", "--groups", group)
			if err != nil {
				return err
			}
			row := leaderRow.FindStringSubmatch(members)
			if row == nil {
				return fmt.Errorf("%s knows no leader in the %s group:\n%s", c.nodes[node-1], group, members)
			}
			if leader == "" {
				leader = row[1]
			}
			if row[1] != leader {
				return fmt.Errorf("the leader of the %s group is %s for %s, but %s for %s", group, leader, c.nodes[0], row[1], c.nodes[node-1])
			}
		}
	}
	return nil
}
