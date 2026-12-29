package steps

import (
	"context"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

func registerLeaders(sc *godog.ScenarioContext, c *cluster.Cluster) {
	var watch *cluster.LeaderWatch

	sc.Given(`^the leaders are watched$`, func(ctx context.Context) {
		watch = c.WatchLeaders(ctx)
	})

	sc.Then(`^node (\d+) leads the (aux|rid|scd) group$`, func(ctx context.Context, node int, group string) error {
		return c.WaitLeader(ctx, node, group)
	})
	sc.Then(`^no Raft group had two leaders in the same term$`, func() error {
		return watch.CheckSingleLeaders()
	})

	// The leaders of a failed scenario are still watched.
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if watch != nil {
			watch.Stop()
		}
		return ctx, nil
	})
}
