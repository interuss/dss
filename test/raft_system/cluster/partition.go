package cluster

import (
	"context"
	"slices"
	"strings"
	"time"
)

const firewallImage = "interuss-local/raft-system-firewall"

// firewall runs a command changing the network of a node.
func (c *Cluster) firewall(ctx context.Context, node int, args ...string) error {
	command := []string{"run", "--rm", "--network", "container:" + c.nodes[node-1], "--cap-add", "NET_ADMIN", firewallImage}
	_, err := docker(ctx, append(command, args...)...)
	return err
}

// Cut drops everything that a node sends to targets.
func (c *Cluster) Cut(ctx context.Context, node int, targets ...int) error {
	var hosts []string
	for _, target := range targets {
		hosts = append(hosts, c.nodes[target-1])
	}
	return c.firewall(ctx, node, "iptables", "-A", "OUTPUT", "-d", strings.Join(hosts, ","), "-j", "DROP")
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

// Reject resets every connection between a node and the other nodes.
func (c *Cluster) Reject(ctx context.Context, node int) error {
	for _, other := range c.Nodes() {
		if other == node {
			continue
		}
		for _, pair := range [][2]int{{node, other}, {other, node}} {
			if err := c.firewall(ctx, pair[0], "iptables", "-A", "OUTPUT", "-d", c.nodes[pair[1]-1], "-p", "tcp", "-j", "REJECT", "--reject-with", "tcp-reset"); err != nil {
				return err
			}
		}
	}
	return nil
}

// RestoreNetwork reverts Cut, Split and Reject on every node.
func (c *Cluster) RestoreNetwork(ctx context.Context) error {
	for _, node := range c.Nodes() {
		if err := c.firewall(ctx, node, "iptables", "-F"); err != nil {
			return err
		}
	}
	return nil
}

// Slow delays everything that a node sends.
func (c *Cluster) Slow(ctx context.Context, node int, delay time.Duration) error {
	return c.firewall(ctx, node, "tc", "qdisc", "add", "dev", "eth0", "root", "netem", "delay", delay.String())
}

// StopSlowing reverts Slow.
func (c *Cluster) StopSlowing(ctx context.Context, node int) error {
	return c.firewall(ctx, node, "tc", "qdisc", "del", "dev", "eth0", "root")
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
