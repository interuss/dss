package cluster

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const firewallImage = "interuss-local/raft-system-firewall"

// termMetric matches the term of a Raft group in the metrics of a node and captures the group and the term.
var termMetric = regexp.MustCompile(`(?m)^raft_term\{.*group="(\w+)".*\} (\S+)$`)

// firewall runs iptables in the network of a node.
func (c *Cluster) firewall(ctx context.Context, node int, args ...string) error {
	command := []string{"run", "--rm", "--network", "container:" + c.nodes[node-1], "--cap-add", "NET_ADMIN", firewallImage, "iptables"}
	_, err := docker(ctx, append(command, args...)...)
	return err
}

// Cut drops everything that a node sends to targets.
func (c *Cluster) Cut(ctx context.Context, node int, targets ...int) error {
	var hosts []string
	for _, target := range targets {
		hosts = append(hosts, c.nodes[target-1])
	}
	return c.firewall(ctx, node, "-A", "OUTPUT", "-d", strings.Join(hosts, ","), "-j", "DROP")
}

// Split cuts the nodes of each side from the nodes of the other sides.
func (c *Cluster) Split(ctx context.Context, sides ...[]int) error {
	for _, side := range sides {
		others := slices.DeleteFunc(slices.Concat(sides...), func(node int) bool { return slices.Contains(side, node) })
		for _, node := range side {
			if err := c.Cut(ctx, node, others...); err != nil {
				return err
			}
		}
	}
	return nil
}

// RestoreNetwork reverts Cut and Split on every node.
func (c *Cluster) RestoreNetwork(ctx context.Context) error {
	for _, node := range c.Nodes() {
		if err := c.firewall(ctx, node, "-F"); err != nil {
			return err
		}
	}
	return nil
}

// FlapLeader isolates the current leader of a Raft group for duration, then reconnects it for duration, several times.
func (c *Cluster) FlapLeader(ctx context.Context, group string, times int, duration time.Duration) error {
	for range times {
		var leader int
		err := waitFor(ctx, func(ctx context.Context) (err error) {
			leader, err = c.Leader(ctx, group)
			return err
		})
		if err != nil {
			return err
		}
		if err := c.Isolate(ctx, leader); err != nil {
			return err
		}
		time.Sleep(duration)
		if err := c.Reconnect(ctx, leader); err != nil {
			return err
		}
		time.Sleep(duration)
	}
	return nil
}

// CheckTermIncrease returns an error if the term of a Raft group increases by more than limit during duration.
func (c *Cluster) CheckTermIncrease(ctx context.Context, group string, limit int, duration time.Duration) error {
	before, err := c.term(ctx, group)
	if err != nil {
		return err
	}
	time.Sleep(duration)
	after, err := c.term(ctx, group)
	if err != nil {
		return err
	}
	if after-before > limit {
		return fmt.Errorf("the term of the %s group increased from %d to %d", group, before, after)
	}
	return nil
}

// term returns the highest term of a Raft group known by the nodes.
func (c *Cluster) term(ctx context.Context, group string) (int, error) {
	highest := 0
	for _, node := range c.Nodes() {
		metrics, err := docker(ctx, "exec", c.nodes[node-1], "curl", "-sS", "--fail", "http://localhost:8079/metrics")
		if err != nil {
			return 0, err
		}
		for _, match := range termMetric.FindAllStringSubmatch(metrics, -1) {
			if match[1] != group {
				continue
			}
			term, err := strconv.ParseFloat(match[2], 64)
			if err != nil {
				return 0, err
			}
			highest = max(highest, int(term))
		}
	}
	if highest == 0 {
		return 0, fmt.Errorf("no node reports the term of the %s group", group)
	}
	return highest, nil
}
