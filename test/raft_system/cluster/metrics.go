package cluster

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"time"
)

var (
	// termMetric matches the term of a Raft group in the metrics of a node and captures the group and the term.
	termMetric = regexp.MustCompile(`(?m)^raft_term\{.*group="(\w+)".*\} (\S+)$`)
	// lagMetric matches the lag of a follower in the metrics of the leader of a Raft group and captures the group, the URL of the follower and the lag.
	lagMetric = regexp.MustCompile(`(?m)^raft_follower_lag_entries\{.*group="(\w+)".*peer_url="([^"]+)".*\} (\S+)$`)
	// snapshotMetric matches the index of the last snapshot of a Raft group in the metrics of a node and captures the group and the index, 0 without a snapshot.
	snapshotMetric = regexp.MustCompile(`(?m)^raft_snapshot_index\{.*group="(\w+)".*\} (\S+)$`)
)

// CheckTermIncrease returns an error if the term of a Raft group increases by more than limit during duration.
func (c *Cluster) CheckTermIncrease(ctx context.Context, group string, limit int, duration time.Duration) error {
	before, err := c.highestTerm(ctx, group)
	if err != nil {
		return err
	}
	time.Sleep(duration)
	after, err := c.highestTerm(ctx, group)
	if err != nil {
		return err
	}
	if after-before > limit {
		return fmt.Errorf("the term of the %s group increased from %d to %d", group, before, after)
	}
	return nil
}

// WaitLag waits until the leader of a Raft group reports that a follower is late, or that it is not.
func (c *Cluster) WaitLag(ctx context.Context, group string, follower int, late bool) error {
	return waitFor(ctx, func(ctx context.Context) error {
		leader, err := c.Leader(ctx, group)
		if err != nil {
			return err
		}
		metrics, err := c.metrics(ctx, leader)
		if err != nil {
			return err
		}
		for _, match := range lagMetric.FindAllStringSubmatch(metrics, -1) {
			if match[1] != group || match[2] != c.urls[follower-1] {
				continue
			}
			if lag := match[3]; (lag != "0") != late {
				return fmt.Errorf("%s reports a lag of %s entries for %s in the %s group", c.nodes[leader-1], lag, c.nodes[follower-1], group)
			}
			return nil
		}
		return fmt.Errorf("%s does not report the lag of %s in the %s group", c.nodes[leader-1], c.nodes[follower-1], group)
	})
}

// CheckSnapshot returns an error unless a node has a snapshot of a Raft group, or has none if expected is false.
func (c *Cluster) CheckSnapshot(ctx context.Context, node int, group string, expected bool) error {
	metrics, err := c.metrics(ctx, node)
	if err != nil {
		return err
	}
	for _, match := range snapshotMetric.FindAllStringSubmatch(metrics, -1) {
		if match[1] != group {
			continue
		}
		if index := match[2]; (index != "0") != expected {
			return fmt.Errorf("the last snapshot of the %s group on %s is at index %s", group, c.nodes[node-1], index)
		}
		return nil
	}
	return fmt.Errorf("%s does not report the index of its last snapshot of the %s group", c.nodes[node-1], group)
}

// highestTerm returns the highest term of a Raft group known by the nodes.
func (c *Cluster) highestTerm(ctx context.Context, group string) (int, error) {
	highest := 0
	for _, node := range c.Nodes() {
		term, err := c.term(ctx, node, group)
		if err != nil {
			return 0, err
		}
		highest = max(highest, term)
	}
	return highest, nil
}

// term returns the term of a Raft group known by a node.
func (c *Cluster) term(ctx context.Context, node int, group string) (int, error) {
	metrics, err := c.metrics(ctx, node)
	if err != nil {
		return 0, err
	}
	return findTerm(metrics, group)
}

// findTerm returns the term of a Raft group in the metrics of a node.
func findTerm(metrics, group string) (int, error) {
	for _, match := range termMetric.FindAllStringSubmatch(metrics, -1) {
		if match[1] != group {
			continue
		}
		term, err := strconv.ParseFloat(match[2], 64)
		return int(term), err
	}
	return 0, fmt.Errorf("no term of the %s group in the metrics", group)
}

func (c *Cluster) metrics(ctx context.Context, node int) (string, error) {
	return docker(ctx, "exec", c.nodes[node-1], "curl", "-sS", "--fail", "http://localhost:8079/metrics")
}
