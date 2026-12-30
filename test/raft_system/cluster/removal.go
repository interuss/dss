package cluster

import (
	"context"
	"slices"
)

// RemoveNode makes a node remove target from each Raft group.
func (c *Cluster) RemoveNode(ctx context.Context, node, target int) error {
	_, err := c.dssctl(ctx, node, "remove", "--url", c.urls[target-1])
	return err
}

// RemoveByOther makes another running node remove target from each Raft group.
func (c *Cluster) RemoveByOther(ctx context.Context, target int) error {
	running, err := c.NodesInState(ctx, "running")
	if err != nil {
		return err
	}
	others := slices.DeleteFunc(running, func(node int) bool { return node == target })
	return c.RemoveNode(ctx, others[0], target)
}

// RemoveNodeByID makes a node remove target from a single Raft group, designated by its ID in this group.
func (c *Cluster) RemoveNodeByID(ctx context.Context, node, target int, group string) error {
	ids, err := c.ids(ctx, target)
	if err != nil {
		return err
	}
	_, err = c.dssctl(ctx, node, "remove", "--groups", group, "--node_id", ids[group])
	return err
}

// CheckRemovalFailed makes a node remove target and returns an error unless it fails in every Raft group with a message containing reason.
func (c *Cluster) CheckRemovalFailed(ctx context.Context, node, target int, reason string) error {
	return checkRejected(c.RemoveNode(ctx, node, target), reason)
}

// DestroyNode deletes the container of a node, which is no longer part of the nodes.
func (c *Cluster) DestroyNode(ctx context.Context, node int) error {
	if _, err := docker(ctx, "rm", "-f", c.nodes[node-1]); err != nil {
		return err
	}
	c.destroyed = append(c.destroyed, node)
	return nil
}
