package steps

import (
	"context"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

func registerRemoval(sc *godog.ScenarioContext, c *cluster.Cluster) {
	sc.When(`^node (\d+) removes node (\d+)$`, func(ctx context.Context, node, target int) error {
		return c.RemoveNode(ctx, node, target)
	})
	sc.When(`^node (\d+) removes node (\d+) from the (aux|rid|scd) group by its ID$`, func(ctx context.Context, node, target int, group string) error {
		return c.RemoveNodeByID(ctx, node, target, group)
	})
	sc.When(`^node (\d+) is destroyed$`, func(ctx context.Context, node int) error {
		return c.DestroyNode(ctx, node)
	})

	sc.Then(`^node (\d+) is removed from each Raft group$`, func(ctx context.Context, node int) error {
		return c.WaitState(ctx, node, "removed")
	})
	sc.Then(`^the removal of node (\d+) by node (\d+) fails with "([^"]+)"$`, func(ctx context.Context, target, node int, reason string) error {
		return c.CheckRemovalFailed(ctx, node, target, reason)
	})
	sc.Then(`^node (\d+) has new IDs$`, func(ctx context.Context, node int) error {
		return c.CheckNewIDs(ctx, node)
	})
}
