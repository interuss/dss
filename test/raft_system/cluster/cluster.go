// Package cluster runs a cluster of DSS nodes using the raft store in local Docker containers.
package cluster

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os/exec"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	image       = "interuss-local/dss"
	network     = "raft-system"
	waitTimeout = 30 * time.Second
)

var (
	raftGroups = []string{"aux", "rid", "scd"}
	// leaderRow matches the row of the leader in the output of dssctl raft list and captures its URL.
	leaderRow = regexp.MustCompile(`(http\S+) +leader`)
	// voterRow matches the row of a voter, which can be the leader, in the output of dssctl raft list and captures its URL.
	voterRow = regexp.MustCompile(`(?m)(http\S+) +(?:leader|voter)$`)
	// nodeID matches the line of a Raft group in the output of dssctl raft node and captures the group and the ID of the node.
	nodeID = regexp.MustCompile(`(\w+): \w+ \(ID (\w+),`)
)

// Cluster is a set of DSS nodes, numbered from 1.
type Cluster struct {
	// nodes are the names of the containers.
	nodes []string
	// initialIDs are the IDs of each node when it was started for the first time, by Raft group.
	initialIDs []map[string]string
	// bootstraps are the last bootstraps started by the nodes, by node.
	bootstraps map[int]*bootstrap
}

// bootstrap is a dssctl raft bootstrap command running in the background.
type bootstrap struct {
	// done is closed when the command ends. err is set before that.
	done chan struct{}
	err  error
}

// New starts size nodes and bootstraps the Raft groups with all of them as voters.
func New(ctx context.Context, size int) (*Cluster, error) {
	c, err := Start(ctx, size)
	if err != nil {
		return nil, err
	}
	c.StartBootstrap(ctx, 1, c.Nodes()[1:]...)
	return c, c.WaitBootstrap(1)
}

// Start starts size nodes, which wait to be added to the Raft groups or to bootstrap them.
func Start(ctx context.Context, size int) (*Cluster, error) {
	// An interrupted run leaves its cluster behind.
	if err := Remove(ctx); err != nil {
		return nil, err
	}
	if _, err := docker(ctx, "network", "create", network); err != nil {
		return nil, err
	}

	c := &Cluster{bootstraps: map[int]*bootstrap{}}
	for range size {
		if err := c.StartNode(ctx); err != nil {
			return nil, err
		}
	}
	return c, nil
}

// Remove deletes the containers and the network of the cluster, if any.
func Remove(ctx context.Context) error {
	containers, err := docker(ctx, "ps", "-aq", "--filter", "network="+network)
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

// Nodes returns the numbers of all the nodes.
func (c *Cluster) Nodes() []int {
	nodes := make([]int, len(c.nodes))
	for i := range nodes {
		nodes[i] = i + 1
	}
	return nodes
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
	c.initialIDs = append(c.initialIDs, ids)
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

// WaitHealthy waits until exactly count nodes are ready in all their Raft groups.
func (c *Cluster) WaitHealthy(ctx context.Context, count int) error {
	return waitFor(ctx, func(ctx context.Context) error {
		if healthy, err := c.HealthyNodes(ctx); len(healthy) != count {
			return fmt.Errorf("%d nodes are healthy instead of %d\n%w", len(healthy), count, err)
		}
		return nil
	})
}

// HealthyNodes returns the nodes that are ready in all their Raft groups, and an error with why the other ones are not.
func (c *Cluster) HealthyNodes(ctx context.Context) ([]int, error) {
	var (
		healthy []int
		errs    []error
	)
	for _, node := range c.Nodes() {
		if _, err := docker(ctx, "exec", c.nodes[node-1], "curl", "-sS", "--fail-with-body", "http://localhost:8080/healthy"); err != nil {
			errs = append(errs, err)
			continue
		}
		healthy = append(healthy, node)
	}
	return healthy, errors.Join(errs...)
}

// CheckNotHealthy returns an error unless a node reports that it is not ready.
func (c *Cluster) CheckNotHealthy(ctx context.Context, node int) error {
	status, err := docker(ctx, "exec", c.nodes[node-1], "curl", "-sS", "-o", "/dev/null", "-w", "%{http_code}", "http://localhost:8080/healthy")
	if err != nil {
		return err
	}
	if status != "503" {
		return fmt.Errorf("the health status of %s is %s instead of 503", c.nodes[node-1], status)
	}
	return nil
}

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

// CheckInitialIDs returns an error unless a node has the same ID as when it was started for the first time in each Raft group.
func (c *Cluster) CheckInitialIDs(ctx context.Context, node int) error {
	ids, err := c.ids(ctx, node)
	if err != nil {
		return err
	}
	if initial := c.initialIDs[node-1]; !maps.Equal(ids, initial) {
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

// dssctl runs dssctl raft on a node.
func (c *Cluster) dssctl(ctx context.Context, node int, args ...string) (string, error) {
	return docker(ctx, append([]string{"exec", c.nodes[node-1], "dssctl", "raft"}, args...)...)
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
