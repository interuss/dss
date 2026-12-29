package steps

import (
	"context"
	"net/http"
	"slices"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
	"github.com/interuss/dss/test/raft_system/workload"
)

func registerWorkload(sc *godog.ScenarioContext, c *cluster.Cluster) {
	var (
		client *workload.Client
		// subscription is the ID of the last subscription created by a client.
		subscription string
		traffic      *workload.Traffic
	)

	sc.When(`^a client creates a subscription on node (\d+)$`, func(ctx context.Context, node int) (err error) {
		client, err = workload.NewClient(c)
		if err != nil {
			return err
		}
		subscription, err = client.CreateSubscription(ctx, node)
		return err
	})
	sc.When(`^clients start writing and reading$`, func(ctx context.Context) (err error) {
		client, err = workload.NewClient(c)
		if err != nil {
			return err
		}
		traffic = client.StartTraffic(ctx, 4, c.Nodes())
		return nil
	})
	sc.When(`^(\d+) clients start writing and reading$`, func(ctx context.Context, count int) (err error) {
		client, err = workload.NewClient(c)
		if err != nil {
			return err
		}
		traffic = client.StartTraffic(ctx, count, c.Nodes())
		return nil
	})
	sc.When(`^clients start writing and reading on the followers of the (aux|rid|scd) group$`, func(ctx context.Context, group string) error {
		leader, err := c.Leader(ctx, group)
		if err != nil {
			return err
		}
		client, err = workload.NewClient(c)
		if err != nil {
			return err
		}
		traffic = client.StartTraffic(ctx, 4, slices.DeleteFunc(c.Nodes(), func(node int) bool { return node == leader }))
		return nil
	})
	sc.When(`^the clients stop$`, func() {
		traffic.Stop()
	})

	sc.Then(`^the subscription is on node (\d+)$`, func(ctx context.Context, node int) error {
		return client.CheckSubscription(ctx, node, subscription, http.StatusOK)
	})
	sc.Then(`^the subscription is not on node (\d+)$`, func(ctx context.Context, node int) error {
		return client.CheckSubscription(ctx, node, subscription, http.StatusNotFound)
	})
	sc.Then(`^the clients can write$`, func(ctx context.Context) error {
		return traffic.WaitWrites(ctx)
	})
	sc.Then(`^the clients write (\d+) times$`, func(ctx context.Context, count int) error {
		return traffic.WaitWriteCount(ctx, count)
	})
	sc.Then(`^no write failed$`, func() error {
		return traffic.CheckNoFailedWrite()
	})
	sc.Then(`^every acknowledged write is on every node$`, func(ctx context.Context) error {
		return traffic.CheckAcknowledged(ctx)
	})
	sc.Then(`^every node has the same data$`, func(ctx context.Context) error {
		return traffic.CheckSameData(ctx)
	})
	sc.Then(`^no read was stale$`, func() error {
		return traffic.CheckNoStaleRead()
	})

	// The clients of a failed scenario are still running.
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		if traffic != nil {
			traffic.Stop()
		}
		return ctx, nil
	})
}
