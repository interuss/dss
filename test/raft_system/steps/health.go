package steps

import (
	"context"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

func registerHealth(sc *godog.ScenarioContext, c *cluster.Cluster) {
	sc.Then(`^every node is healthy$`, func(ctx context.Context) error {
		return c.WaitHealthy(ctx, len(c.Nodes()))
	})
	sc.Then(`^(\d+) nodes? (?:is|are) healthy$`, func(ctx context.Context, count int) error {
		return c.WaitHealthy(ctx, count)
	})
	sc.Then(`^node (\d+) is not healthy$`, func(ctx context.Context, node int) error {
		return c.CheckNotHealthy(ctx, node)
	})
}
