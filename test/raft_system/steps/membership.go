package steps

import (
	"context"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

func registerMembership(sc *godog.ScenarioContext, c *cluster.Cluster) {
	sc.Then(`^node (\d+) is (?:a )?(waiting|member) in each Raft group$`, func(ctx context.Context, node int, state string) error {
		return c.CheckState(ctx, node, state)
	})
	sc.Then(`^(\d+) nodes? (?:is|are) waiting in each Raft group$`, func(ctx context.Context, count int) error {
		return c.CheckStateCount(ctx, count, "waiting")
	})

	sc.Then(`^every node sees the same (\d+) voters? in each Raft group$`, func(ctx context.Context, count int) error {
		return c.CheckVoters(ctx, count, c.Nodes()...)
	})
	sc.Then(`^every healthy node sees the same (\d+) voters? in each Raft group$`, func(ctx context.Context, count int) error {
		healthy, _ := c.HealthyNodes(ctx)
		return c.CheckVoters(ctx, count, healthy...)
	})
	sc.Then(`^every node sees the same leader in each Raft group$`, func(ctx context.Context) error {
		return c.CheckSameLeader(ctx)
	})
}
