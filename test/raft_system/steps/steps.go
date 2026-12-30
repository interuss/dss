package steps

import (
	"context"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

// Initialize registers the steps for a scenario, which gets its own cluster.
func Initialize(sc *godog.ScenarioContext) {
	c := cluster.New()
	sc.Before(func(ctx context.Context, _ *godog.Scenario) (context.Context, error) {
		return ctx, cluster.CreateNetwork(ctx)
	})

	registerNodes(sc, c)
	registerBootstrap(sc, c)
	registerHealth(sc, c)
	registerMembership(sc, c)
	registerAddition(sc, c)
	registerRemoval(sc, c)
	registerTLS(sc, c)
	registerLeaders(sc, c)
	registerFailures(sc, c)
	registerPartition(sc, c)
	registerWorkload(sc, c)

	registerKnownBug(sc)
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		return ctx, cluster.Remove(ctx)
	})
}
