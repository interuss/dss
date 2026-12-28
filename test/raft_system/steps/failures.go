package steps

import (
	"context"
	"slices"
	"time"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
	"github.com/interuss/dss/test/raft_system/workload"
)

func registerFailures(sc *godog.ScenarioContext, c *cluster.Cluster) {
	// thatNode is the last node chosen by its role.
	var thatNode int
	// chooseFollower sets thatNode to a follower of a Raft group and returns the leader of the group.
	chooseFollower := func(ctx context.Context, group string) (leader int, err error) {
		leader, err = c.Leader(ctx, group)
		if err != nil {
			return 0, err
		}
		thatNode, err = c.Follower(ctx, group)
		return leader, err
	}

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
	sc.When(`^the leader of the (aux|rid|scd) group can no longer send to a follower$`, func(ctx context.Context, group string) error {
		leader, err := chooseFollower(ctx, group)
		if err != nil {
			return err
		}
		return c.Cut(ctx, leader, thatNode)
	})
	sc.When(`^a follower of the (aux|rid|scd) group can no longer send to the leader$`, func(ctx context.Context, group string) error {
		leader, err := chooseFollower(ctx, group)
		if err != nil {
			return err
		}
		return c.Cut(ctx, thatNode, leader)
	})
	sc.When(`^the leader and a follower of the (aux|rid|scd) group can no longer send to each other$`, func(ctx context.Context, group string) error {
		leader, err := chooseFollower(ctx, group)
		if err != nil {
			return err
		}
		return c.Split(ctx, []int{leader}, []int{thatNode})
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
	sc.Then(`^the other nodes accept writes$`, func(ctx context.Context) error {
		client, err := workload.NewClient(c)
		if err != nil {
			return err
		}
		return client.WaitWritable(ctx, slices.DeleteFunc(c.Nodes(), func(node int) bool { return node == thatNode })...)
	})
}
