package steps

import (
	"context"
	"strings"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

func registerNodes(sc *godog.ScenarioContext, c *cluster.Cluster) {
	sc.Given(`^a cluster of (\d+) nodes$`, func(ctx context.Context, size int) error {
		return c.Form(ctx, size)
	})
	sc.Given(`^(\d+) waiting nodes?$`, func(ctx context.Context, count int) error {
		return c.StartNodes(ctx, count)
	})
	sc.Given(`^a waiting node with cluster ID (\d+)$`, func(ctx context.Context, clusterID string) error {
		return c.StartNode(ctx, "-raft_cluster_id", clusterID)
	})
	sc.Given(`^a waiting node with the flags "([^"]+)"$`, func(ctx context.Context, flags string) error {
		return c.StartNode(ctx, strings.Fields(flags)...)
	})

	sc.When(`^node (\d+) is stopped$`, func(ctx context.Context, node int) error {
		return c.StopNode(ctx, node)
	})
	sc.When(`^node (\d+) is restarted$`, func(ctx context.Context, node int) error {
		return c.RestartNode(ctx, node)
	})
	sc.When(`^the nodes are restarted one at a time$`, func(ctx context.Context) error {
		return c.RestartNodes(ctx)
	})
	sc.When(`^node (\d+) cannot reach node (\d+)$`, func(ctx context.Context, node, target int) error {
		return c.Block(ctx, node, target)
	})
	sc.When(`^node (\d+) can reach node (\d+) again$`, func(ctx context.Context, node, target int) error {
		return c.Unblock(ctx, node, target)
	})

	sc.Then(`^node (\d+) has its initial IDs$`, func(ctx context.Context, node int) error {
		return c.CheckInitialIDs(ctx, node)
	})
	sc.Then(`^node (\d+) exits with "([^"]+)"$`, func(ctx context.Context, node int, reason string) error {
		return c.CheckExited(ctx, node, reason)
	})
}
