package cluster

import (
	"context"
	"errors"
	"fmt"
)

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
