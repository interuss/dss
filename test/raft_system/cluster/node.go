package cluster

import (
	"context"
	"fmt"
	"maps"
	"regexp"
)

// nodeID matches the line of a Raft group in the output of dssctl raft node and captures the group and the ID of the node.
var nodeID = regexp.MustCompile(`(\w+): \w+ \(ID (\w+),`)

// Nodes returns the numbers of all the nodes.
func (c *Cluster) Nodes() []int {
	nodes := make([]int, len(c.nodes))
	for i := range nodes {
		nodes[i] = i + 1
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

// StartNode starts an additional waiting node, with flags added to the ones of core-service.
func (c *Cluster) StartNode(ctx context.Context, flags ...string) error {
	name := fmt.Sprintf("raft-system-%d", len(c.nodes)+1)
	args := []string{"run", "-d", "--name", name, "--network", network, image,
		"core-service",
		"-store_type", "raft",
		"-raft_peer_url", peerURL(name),
		"-raft_insecure",
		"-enable_scd",
		"-public_key_files", "/test-certs/auth2.pem",
		"-accepted_jwt_audiences", "localhost",
		"-locality", name,
		"-public_endpoint", "http://" + name + ":8080",
	}
	if _, err := docker(ctx, append(args, flags...)...); err != nil {
		return err
	}
	c.nodes = append(c.nodes, name)
	if err := waitAdmin(ctx, name); err != nil {
		return err
	}
	ids, err := c.ids(ctx, len(c.nodes))
	c.initialIDs[len(c.nodes)] = ids
	return err
}

// StopNode stops a node.
func (c *Cluster) StopNode(ctx context.Context, node int) error {
	_, err := docker(ctx, "stop", c.nodes[node-1])
	return err
}

// RestartNode restarts a node, which can be stopped.
func (c *Cluster) RestartNode(ctx context.Context, node int) error {
	if _, err := docker(ctx, "restart", c.nodes[node-1]); err != nil {
		return err
	}
	return waitAdmin(ctx, c.nodes[node-1])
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

func peerURL(host string) string {
	return fmt.Sprintf("http://%s:9000", host)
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
