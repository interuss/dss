// Package cluster runs a cluster of DSS nodes using the raft store in local Docker containers.
package cluster

import (
	"context"
	"fmt"
	"os/exec"
	"regexp"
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
)

// Cluster is a set of DSS nodes that are members of the same Raft groups.
type Cluster struct {
	// nodes are the names of the containers.
	nodes []string
}

// New starts size nodes and bootstraps the Raft groups with all of them as voters.
func New(ctx context.Context, size int) (*Cluster, error) {
	// An interrupted run leaves its cluster behind.
	if err := Remove(ctx); err != nil {
		return nil, err
	}
	if _, err := docker(ctx, "network", "create", network); err != nil {
		return nil, err
	}

	c := &Cluster{}
	var urls []string
	for i := range size {
		node := fmt.Sprintf("raft-system-%d", i+1)
		url := fmt.Sprintf("http://%s:9000", node)
		_, err := docker(ctx, "run", "-d", "--name", node, "--network", network, image,
			"core-service",
			"-store_type", "raft",
			"-raft_peer_url", url,
			"-raft_insecure",
			"-enable_scd",
			"-public_key_files", "/test-certs/auth2.pem",
			"-accepted_jwt_audiences", "localhost",
			"-locality", node,
			"-public_endpoint", "http://"+node+":8080",
		)
		if err != nil {
			return nil, err
		}
		c.nodes = append(c.nodes, node)
		urls = append(urls, url)
	}

	for _, node := range c.nodes {
		err := waitFor(ctx, func(ctx context.Context) error {
			_, err := docker(ctx, "exec", node, "dssctl", "raft", "node")
			return err
		})
		if err != nil {
			return nil, fmt.Errorf("admin API of %s not available: %w", node, err)
		}
	}
	if _, err := docker(ctx, "exec", c.nodes[0], "dssctl", "raft", "bootstrap", "--peers", strings.Join(urls[1:], ",")); err != nil {
		return nil, err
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

// WaitHealthy waits until every node is ready in all its Raft groups.
func (c *Cluster) WaitHealthy(ctx context.Context) error {
	for _, node := range c.nodes {
		err := waitFor(ctx, func(ctx context.Context) error {
			_, err := docker(ctx, "exec", node, "curl", "-sS", "--fail-with-body", "http://localhost:8080/healthy")
			return err
		})
		if err != nil {
			return fmt.Errorf("%s is not healthy: %w", node, err)
		}
	}
	return nil
}

// CheckSameLeader returns an error unless, in each Raft group, all the nodes know the same leader.
func (c *Cluster) CheckSameLeader(ctx context.Context) error {
	for _, group := range raftGroups {
		var leader string
		for _, node := range c.nodes {
			members, err := docker(ctx, "exec", node, "dssctl", "raft", "list", "--groups", group)
			if err != nil {
				return err
			}
			row := leaderRow.FindStringSubmatch(members)
			if row == nil {
				return fmt.Errorf("%s knows no leader in the %s group:\n%s", node, group, members)
			}
			if leader == "" {
				leader = row[1]
			}
			if row[1] != leader {
				return fmt.Errorf("the leader of the %s group is %s for %s, but %s for %s", group, leader, c.nodes[0], row[1], node)
			}
		}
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
