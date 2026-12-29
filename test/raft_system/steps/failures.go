package steps

import (
	"context"
	"time"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
	"github.com/interuss/dss/test/raft_system/workload"
)

func registerFailures(sc *godog.ScenarioContext, c *cluster.Cluster) {
	// thatNode is the last node chosen by its role.
	var thatNode int

	sc.When(`^the leader of the (aux|rid|scd) group is killed$`, func(ctx context.Context, group string) (err error) {
		thatNode, err = c.Leader(ctx, group)
		if err != nil {
			return err
		}
		return c.KillNode(ctx, thatNode)
	})
	sc.When(`^a follower of the (aux|rid|scd) group is isolated$`, func(ctx context.Context, group string) (err error) {
		thatNode, err = c.Follower(ctx, group)
		if err != nil {
			return err
		}
		return c.Isolate(ctx, thatNode)
	})
	sc.When(`^that node is restarted$`, func(ctx context.Context) error {
		return c.RestartNode(ctx, thatNode)
	})
	sc.When(`^that node is reconnected$`, func(ctx context.Context) error {
		return c.Reconnect(ctx, thatNode)
	})

	sc.Then(`^another node leads each Raft group within (\d+) seconds$`, func(ctx context.Context, seconds int) error {
		return c.WaitOtherLeaders(ctx, thatNode, time.Duration(seconds)*time.Second)
	})
	sc.Then(`^that node refuses requests$`, func(ctx context.Context) error {
		client, err := workload.NewClient(c)
		if err != nil {
			return err
		}
		return client.CheckRefused(ctx, thatNode)
	})
}
