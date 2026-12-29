package steps

import (
	"context"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

// Initialize registers the steps for a scenario, which gets its own cluster.
func Initialize(sc *godog.ScenarioContext) {
	var c *cluster.Cluster

	sc.Given(`^a cluster of (\d+) nodes$`, func(ctx context.Context, size int) (err error) {
		c, err = cluster.New(ctx, size)
		return err
	})
	sc.Then(`^every node is healthy$`, func(ctx context.Context) error {
		return c.WaitHealthy(ctx)
	})
	sc.Then(`^every node sees the same leader in each Raft group$`, func(ctx context.Context) error {
		return c.CheckSameLeader(ctx)
	})

	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		return ctx, cluster.Remove(ctx)
	})
}
