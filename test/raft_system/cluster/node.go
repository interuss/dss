package cluster

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// nodeID matches the line of a Raft group in the output of dssctl raft node and captures the group and the ID of the node.
var nodeID = regexp.MustCompile(`(\w+): \w+ \(ID (\w+),`)

// Nodes returns the numbers of all the nodes, except the destroyed ones.
func (c *Cluster) Nodes() []int {
	var nodes []int
	for i := range c.nodes {
		if node := i + 1; !slices.Contains(c.destroyed, node) {
			nodes = append(nodes, node)
		}
	}
	return nodes
}

// StartNodes starts count additional waiting nodes.
func (c *Cluster) StartNodes(ctx context.Context, count int) error {
	for range count {
		if err := c.StartNode(ctx); err != nil {
			return err
		}
	}
	return nil
}

// StartNode starts an additional waiting node without TLS, with flags added to the ones of core-service.
func (c *Cluster) StartNode(ctx context.Context, flags ...string) error {
	if err := c.createNode(ctx, "http", append([]string{"-raft_insecure"}, flags...)...); err != nil {
		return err
	}
	if _, err := docker(ctx, "start", c.nodes[len(c.nodes)-1]); err != nil {
		return err
	}
	return c.waitStarted(ctx, len(c.nodes))
}

// createNode creates the container of an additional node, with flags added to the ones of core-service.
func (c *Cluster) createNode(ctx context.Context, scheme string, flags ...string) error {
	name := fmt.Sprintf("raft-system-%d", len(c.nodes)+1)
	url := peerURL(scheme, name)
	args := []string{"create", "--name", name, "--network", network, image,
		"core-service",
		"-store_type", "raft",
		"-raft_peer_url", url,
		"-enable_scd",
		"-enable_metrics",
		"-public_key_files", "/test-certs/auth2.pem",
		"-accepted_jwt_audiences", "localhost",
		"-locality", name,
		"-public_endpoint", "http://" + name + ":8080",
	}
	if _, err := docker(ctx, append(args, flags...)...); err != nil {
		return err
	}
	c.nodes = append(c.nodes, name)
	c.urls = append(c.urls, url)
	return nil
}

// waitStarted waits until a node launched for the first time is started, and records its IDs.
func (c *Cluster) waitStarted(ctx context.Context, node int) error {
	if err := waitAdmin(ctx, c.nodes[node-1]); err != nil {
		return err
	}
	ids, err := c.ids(ctx, node)
	c.initialIDs[node] = ids
	return err
}

// StopNode stops a node.
func (c *Cluster) StopNode(ctx context.Context, node int) error {
	_, err := docker(ctx, "stop", c.nodes[node-1])
	return err
}

// LaunchNode starts a stopped node, without waiting for it to be started.
func (c *Cluster) LaunchNode(ctx context.Context, node int) error {
	_, err := docker(ctx, "start", c.nodes[node-1])
	return err
}

// NodesInState returns the nodes whose container is in state: running, paused or exited.
func (c *Cluster) NodesInState(ctx context.Context, state string) ([]int, error) {
	var nodes []int
	for _, node := range c.Nodes() {
		status, err := docker(ctx, "inspect", "-f", "{{.State.Status}}", c.nodes[node-1])
		if err != nil {
			return nil, err
		}
		if strings.TrimSpace(status) == state {
			nodes = append(nodes, node)
		}
	}
	return nodes, nil
}

// RestartNode restarts a node, which can be stopped.
func (c *Cluster) RestartNode(ctx context.Context, node int) error {
	if _, err := docker(ctx, "restart", c.nodes[node-1]); err != nil {
		return err
	}
	return waitAdmin(ctx, c.nodes[node-1])
}

// LoseData restarts a node without its data directory.
func (c *Cluster) LoseData(ctx context.Context, node int) error {
	if _, err := docker(ctx, "exec", c.nodes[node-1], "mv", "raft_data", "raft_data.lost"); err != nil {
		return err
	}
	return c.RestartNode(ctx, node)
}

// RestartNodes restarts the nodes one at a time, waiting for all of them to be healthy before restarting the next one.
func (c *Cluster) RestartNodes(ctx context.Context) error {
	for _, node := range c.Nodes() {
		if err := c.RestartNode(ctx, node); err != nil {
			return err
		}
		if err := c.WaitHealthy(ctx, len(c.Nodes())); err != nil {
			return fmt.Errorf("after the restart of %s: %w", c.nodes[node-1], err)
		}
	}
	return nil
}

// Block prevents node from opening connections to target. It still answers its requests.
func (c *Cluster) Block(ctx context.Context, node, target int) error {
	// Connecting to the broadcast address fails immediately, whereas a connection to an unused address could hang after Unblock.
	script := fmt.Sprintf("echo '255.255.255.255 %s' >> /etc/hosts", c.nodes[target-1])
	_, err := docker(ctx, "exec", c.nodes[node-1], "sh", "-c", script)
	return err
}

// Unblock reverts Block.
func (c *Cluster) Unblock(ctx context.Context, node, target int) error {
	script := fmt.Sprintf(`hosts=$(grep -v '^255.255.255.255 %s$' /etc/hosts) && echo "$hosts" > /etc/hosts`, c.nodes[target-1])
	_, err := docker(ctx, "exec", c.nodes[node-1], "sh", "-c", script)
	return err
}

// CheckInitialIDs returns an error unless a node has the same ID as when it was started for the first time in each Raft group.
func (c *Cluster) CheckInitialIDs(ctx context.Context, node int) error {
	ids, err := c.ids(ctx, node)
	if err != nil {
		return err
	}
	if initial := c.initialIDs[node]; !maps.Equal(ids, initial) {
		return fmt.Errorf("the IDs of %s are %v instead of %v", c.nodes[node-1], ids, initial)
	}
	return nil
}

// CheckNewIDs returns an error if a node has the same ID as when it was started for the first time in a Raft group.
func (c *Cluster) CheckNewIDs(ctx context.Context, node int) error {
	ids, err := c.ids(ctx, node)
	if err != nil {
		return err
	}
	for group, id := range ids {
		if id == c.initialIDs[node][group] {
			return fmt.Errorf("%s still has ID %s in the %s group", c.nodes[node-1], id, group)
		}
	}
	return nil
}

// CheckExited waits until a node exits and returns an error unless its logs contain reason.
func (c *Cluster) CheckExited(ctx context.Context, node int, reason string) error {
	err := waitFor(ctx, func(ctx context.Context) error {
		running, err := docker(ctx, "inspect", "-f", "{{.State.Running}}", c.nodes[node-1])
		if err != nil {
			return err
		}
		if strings.TrimSpace(running) != "false" {
			return fmt.Errorf("%s is still running", c.nodes[node-1])
		}
		return nil
	})
	if err != nil {
		return err
	}
	logs, err := docker(ctx, "logs", c.nodes[node-1])
	if err != nil {
		return err
	}
	if !strings.Contains(logs, reason) {
		return fmt.Errorf("%s exited without %q in its logs:\n%s", c.nodes[node-1], reason, logs)
	}
	return nil
}

// ids returns the IDs of a node, by Raft group.
func (c *Cluster) ids(ctx context.Context, node int) (map[string]string, error) {
	states, err := c.dssctl(ctx, node, "node")
	if err != nil {
		return nil, err
	}
	ids := map[string]string{}
	for _, match := range nodeID.FindAllStringSubmatch(states, -1) {
		ids[match[1]] = match[2]
	}
	if len(ids) != len(raftGroups) {
		return nil, fmt.Errorf("%s has an ID in %d Raft groups instead of %d:\n%s", c.nodes[node-1], len(ids), len(raftGroups), states)
	}
	return ids, nil
}

func peerURL(scheme, host string) string {
	return fmt.Sprintf("%s://%s:9000", scheme, host)
}

// waitAdmin waits until the admin API of the node running in container is available.
func waitAdmin(ctx context.Context, container string) error {
	err := waitFor(ctx, func(ctx context.Context) error {
		_, err := docker(ctx, "exec", container, "dssctl", "raft", "node")
		return err
	})
	if err != nil {
		return fmt.Errorf("admin API of %s not available: %w", container, err)
	}
	return nil
}
