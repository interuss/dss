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
	var (
		// chosen are the last nodes chosen by their role, called "that node" or "those nodes" in the sentences.
		chosen []int
		// before are the leaderships when the followers were chosen, by Raft group.
		before map[string]cluster.Leadership
	)
	failures := map[string]func(ctx context.Context, node int) error{
		"killed":   c.KillNode,
		"stopped":  c.StopNode,
		"frozen":   c.Freeze,
		"isolated": c.Isolate,
	}
	recoveries := map[string]func(ctx context.Context, node int) error{
		"restarted":        c.RestartNode,
		"unfrozen":         c.Unfreeze,
		"reconnected":      c.Reconnect,
		"no longer slowed": c.StopSlowing,
	}
	// chooseFollowers sets chosen to count followers of a Raft group and returns the leader of the group.
	chooseFollowers := func(ctx context.Context, group string, count int) (leader int, err error) {
		before, err = c.Leaderships(ctx)
		if err != nil {
			return 0, err
		}
		leader = before[group].Leader
		chosen = slices.DeleteFunc(c.Nodes(), func(node int) bool { return node == leader })[:count]
		return leader, nil
	}
	failFollowers := func(ctx context.Context, group string, count int, fail func(ctx context.Context, node int) error) error {
		if _, err := chooseFollowers(ctx, group, count); err != nil {
			return err
		}
		for _, node := range chosen {
			if err := fail(ctx, node); err != nil {
				return err
			}
		}
		return nil
	}

	sc.When(`^the leader of the (aux|rid|scd) group is killed$`, func(ctx context.Context, group string) error {
		leader, err := c.Leader(ctx, group)
		if err != nil {
			return err
		}
		chosen = []int{leader}
		return c.KillNode(ctx, leader)
	})
	sc.When(`^a follower of the (aux|rid|scd) group is (killed|stopped|frozen|isolated)$`, func(ctx context.Context, group, failure string) error {
		return failFollowers(ctx, group, 1, failures[failure])
	})
	sc.When(`^(\d+) followers of the (aux|rid|scd) group are (killed|stopped|frozen|isolated)$`, func(ctx context.Context, count int, group, failure string) error {
		return failFollowers(ctx, group, count, failures[failure])
	})
	sc.When(`^(\d+) followers of the (aux|rid|scd) group are slowed by (\d+) ms$`, func(ctx context.Context, count int, group string, delay int) error {
		return failFollowers(ctx, group, count, func(ctx context.Context, node int) error {
			return c.Slow(ctx, node, time.Duration(delay)*time.Millisecond)
		})
	})
	sc.When(`^the leader of the (aux|rid|scd) group can no longer send to a follower$`, func(ctx context.Context, group string) error {
		leader, err := chooseFollowers(ctx, group, 1)
		if err != nil {
			return err
		}
		return c.Cut(ctx, leader, chosen[0])
	})
	sc.When(`^a follower of the (aux|rid|scd) group can no longer send to the leader$`, func(ctx context.Context, group string) error {
		leader, err := chooseFollowers(ctx, group, 1)
		if err != nil {
			return err
		}
		return c.Cut(ctx, chosen[0], leader)
	})
	sc.When(`^the leader and a follower of the (aux|rid|scd) group can no longer send to each other$`, func(ctx context.Context, group string) error {
		leader, err := chooseFollowers(ctx, group, 1)
		if err != nil {
			return err
		}
		return c.Split(ctx, []int{leader}, chosen)
	})
	sc.When(`^(?:that node is|those nodes are) (restarted|unfrozen|reconnected|no longer slowed)$`, func(ctx context.Context, recovery string) error {
		for _, node := range chosen {
			if err := recoveries[recovery](ctx, node); err != nil {
				return err
			}
		}
		return nil
	})

	sc.Then(`^another node leads each Raft group within (\d+) seconds$`, func(ctx context.Context, seconds int) error {
		return c.WaitOtherLeaders(ctx, chosen[0], time.Duration(seconds)*time.Second)
	})
	sc.Then(`^the Raft groups led by the other nodes keep their leader and term for (\d+) seconds$`, func(ctx context.Context, seconds int) error {
		return c.CheckLeadershipsKept(ctx, before, chosen, time.Duration(seconds)*time.Second)
	})
	sc.Then(`^the leader of the (aux|rid|scd) group reports (a|no) lag for that node$`, func(ctx context.Context, group, lag string) error {
		return c.WaitLag(ctx, group, chosen[0], lag == "a")
	})
	sc.Then(`^that node refuses requests$`, func(ctx context.Context) error {
		client, err := workload.NewClient(c)
		if err != nil {
			return err
		}
		return client.CheckRefused(ctx, chosen...)
	})
	sc.Then(`^the other nodes accept writes$`, func(ctx context.Context) error {
		client, err := workload.NewClient(c)
		if err != nil {
			return err
		}
		return client.WaitWritable(ctx, slices.DeleteFunc(c.Nodes(), func(node int) bool { return slices.Contains(chosen, node) })...)
	})
}
