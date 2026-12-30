package steps

import (
	"context"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
	"github.com/interuss/dss/test/raft_system/workload"
)

func registerPartition(sc *godog.ScenarioContext, c *cluster.Cluster) {
	disturbances := map[string][]string{
		"reorders":   {"delay", "50ms", "reorder", "25%", "50%"},
		"duplicates": {"duplicate", "5%"},
		"corrupts":   {"corrupt", "1%"},
	}

	sc.When(`^the network is split between (nodes? \d.*)$`, func(ctx context.Context, list string) error {
		var sides [][]int
		for _, s := range strings.Split(list, "node")[1:] {
			side, err := numbers(s)
			if err != nil {
				return err
			}
			sides = append(sides, side)
		}
		return c.Split(ctx, sides...)
	})
	sc.When(`^the network is restored$`, func(ctx context.Context) error {
		return c.RestoreNetwork(ctx)
	})
	sc.When(`^the leader of the (aux|rid|scd) group is isolated (\d+) times for (\d+) seconds$`, func(ctx context.Context, group string, times, seconds int) error {
		return c.FlapLeader(ctx, group, times, time.Duration(seconds)*time.Second)
	})
	sc.When(`^the network loses (\d+%) of the messages for (\d+) seconds$`, func(ctx context.Context, loss string, seconds int) error {
		return c.DisturbAll(ctx, time.Duration(seconds)*time.Second, "loss", loss)
	})
	sc.When(`^the network (reorders|duplicates|corrupts) messages for (\d+) seconds$`, func(ctx context.Context, disturbance string, seconds int) error {
		return c.DisturbAll(ctx, time.Duration(seconds)*time.Second, disturbances[disturbance]...)
	})

	sc.Then(`^the term of the (aux|rid|scd) group increases by (\d+) at most in (\d+) seconds$`, func(ctx context.Context, group string, limit, seconds int) error {
		return c.CheckTermIncrease(ctx, group, limit, time.Duration(seconds)*time.Second)
	})
	sc.Then(`^nodes? (\d.*) accepts? writes$`, func(ctx context.Context, list string) error {
		nodes, err := numbers(list)
		if err != nil {
			return err
		}
		client, err := workload.NewClient(c)
		if err != nil {
			return err
		}
		return client.WaitWritable(ctx, nodes...)
	})
	sc.Then(`^nodes? (\d.*) refuses? requests$`, func(ctx context.Context, list string) error {
		nodes, err := numbers(list)
		if err != nil {
			return err
		}
		client, err := workload.NewClient(c)
		if err != nil {
			return err
		}
		return client.CheckRefused(ctx, nodes...)
	})
}
