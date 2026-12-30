package steps

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
	"github.com/interuss/dss/test/raft_system/workload"
)

func registerFailures(sc *godog.ScenarioContext, c *cluster.Cluster) {
	var (
		// chosen are the last nodes chosen by their role, called "that node" or "those nodes" in the sentences.
		chosen []int
		// before are the leaderships when the nodes were chosen, by Raft group.
		before map[string]cluster.Leadership
	)
	failures := map[string]func(ctx context.Context, node int) error{
		"killed":   c.KillNode,
		"stopped":  c.StopNode,
		"frozen":   c.Freeze,
		"isolated": c.Isolate,
		"demoted":  c.Demote,
	}
	recoveries := map[string]func(ctx context.Context, node int) error{
		"starting":                  c.LaunchNode,
		"restarted":                 c.RestartNode,
		"unfrozen":                  c.Unfreeze,
		"reconnected":               c.Reconnect,
		"no longer slowed":          c.StopSlowing,
		"no longer losing messages": c.StopLosing,
	}
	// roles returns the leader and the followers of a Raft group.
	roles := func(ctx context.Context, group string) (leader int, followers []int, err error) {
		before, err = c.Leaderships(ctx)
		if err != nil {
			return 0, nil, err
		}
		leader = before[group].Leader
		return leader, slices.DeleteFunc(c.Nodes(), func(node int) bool { return node == leader }), nil
	}
	fail := func(ctx context.Context, failure func(ctx context.Context, node int) error, nodes ...int) error {
		chosen = nodes
		for _, node := range nodes {
			if err := failure(ctx, node); err != nil {
				return err
			}
		}
		return nil
	}

	sc.When(`^the leader of the (aux|rid|scd) group is (killed|stopped|frozen|isolated|demoted)$`, func(ctx context.Context, group, failure string) error {
		leader, _, err := roles(ctx, group)
		if err != nil {
			return err
		}
		return fail(ctx, failures[failure], leader)
	})
	sc.When(`^the leader and a follower of the (aux|rid|scd) group are (killed|stopped|frozen|isolated)$`, func(ctx context.Context, group, failure string) error {
		leader, followers, err := roles(ctx, group)
		if err != nil {
			return err
		}
		return fail(ctx, failures[failure], leader, followers[0])
	})
	sc.When(`^a follower of the (aux|rid|scd) group is (killed|stopped|frozen|isolated)$`, func(ctx context.Context, group, failure string) error {
		_, followers, err := roles(ctx, group)
		if err != nil {
			return err
		}
		return fail(ctx, failures[failure], followers[0])
	})
	sc.When(`^(\d+) followers of the (aux|rid|scd) group are (killed|stopped|frozen|isolated)$`, func(ctx context.Context, count int, group, failure string) error {
		_, followers, err := roles(ctx, group)
		if err != nil {
			return err
		}
		return fail(ctx, failures[failure], followers[:count]...)
	})
	sc.When(`^(\d+) followers of the (aux|rid|scd) group are slowed by (\d+) ms$`, func(ctx context.Context, count int, group string, delay int) error {
		_, followers, err := roles(ctx, group)
		if err != nil {
			return err
		}
		return fail(ctx, func(ctx context.Context, node int) error {
			return c.Slow(ctx, node, time.Duration(delay)*time.Millisecond)
		}, followers[:count]...)
	})
	sc.When(`^(the leader|a follower) of the (aux|rid|scd) group is (slowed by|losing) (\d+)(?: ms|% of its messages)$`, func(ctx context.Context, role, group, disturbance string, amount int) error {
		node, followers, err := roles(ctx, group)
		if err != nil {
			return err
		}
		if role == "a follower" {
			node = followers[0]
		}
		return fail(ctx, func(ctx context.Context, node int) error {
			if disturbance == "losing" {
				return c.Lose(ctx, node, amount)
			}
			return c.Slow(ctx, node, time.Duration(amount)*time.Millisecond)
		}, node)
	})
	sc.When(`^every node is (slowed by|losing) (\d+)(?: ms|% of its messages)$`, func(ctx context.Context, disturbance string, amount int) error {
		return fail(ctx, func(ctx context.Context, node int) error {
			if disturbance == "losing" {
				return c.Lose(ctx, node, amount)
			}
			return c.Slow(ctx, node, time.Duration(amount)*time.Millisecond)
		}, c.Nodes()...)
	})
	sc.When(`^the connections of the leader of the (aux|rid|scd) group are rejected$`, func(ctx context.Context, group string) error {
		leader, _, err := roles(ctx, group)
		if err != nil {
			return err
		}
		return fail(ctx, c.Reject, leader)
	})
	sc.When(`^the leader of the (aux|rid|scd) group can no longer send to a follower$`, func(ctx context.Context, group string) error {
		leader, followers, err := roles(ctx, group)
		if err != nil {
			return err
		}
		chosen = followers[:1]
		return c.Cut(ctx, leader, chosen...)
	})
	sc.When(`^a follower of the (aux|rid|scd) group can no longer send to the leader$`, func(ctx context.Context, group string) error {
		leader, followers, err := roles(ctx, group)
		if err != nil {
			return err
		}
		chosen = followers[:1]
		return c.Cut(ctx, chosen[0], leader)
	})
	sc.When(`^the leader and a follower of the (aux|rid|scd) group can no longer send to each other$`, func(ctx context.Context, group string) error {
		leader, followers, err := roles(ctx, group)
		if err != nil {
			return err
		}
		chosen = followers[:1]
		return c.Split(ctx, []int{leader}, chosen)
	})
	sc.When(`^(?:that node is|those nodes are) (starting|restarted|unfrozen|reconnected|no longer slowed|no longer losing messages)$`, func(ctx context.Context, recovery string) error {
		for _, node := range chosen {
			if err := recoveries[recovery](ctx, node); err != nil {
				return err
			}
		}
		return nil
	})
	sc.When(`^the frozen nodes are unfrozen$`, func(ctx context.Context) error {
		frozen, err := c.NodesInState(ctx, "paused")
		if err != nil {
			return err
		}
		for _, node := range frozen {
			if err := c.Unfreeze(ctx, node); err != nil {
				return err
			}
		}
		return nil
	})
	sc.When(`^(the leader|a follower) of the (aux|rid|scd) group is removed$`, func(ctx context.Context, role, group string) error {
		node, followers, err := roles(ctx, group)
		if err != nil {
			return err
		}
		if role == "a follower" {
			node = followers[0]
		}
		return fail(ctx, c.RemoveByOther, node)
	})
	sc.When(`^that node is removed$`, func(ctx context.Context) error {
		return c.RemoveByOther(ctx, chosen[0])
	})
	sc.When(`^that node is destroyed$`, func(ctx context.Context) error {
		return c.DestroyNode(ctx, chosen[0])
	})

	sc.Then(`^another node leads each Raft group within (\d+) seconds$`, func(ctx context.Context, seconds int) error {
		return c.WaitOtherLeaders(ctx, chosen, time.Duration(seconds)*time.Second)
	})
	sc.Then(`^that node leads no Raft group$`, func(ctx context.Context) error {
		return c.WaitNotLeader(ctx, chosen[0])
	})
	sc.Then(`^that node is removed from each Raft group$`, func(ctx context.Context) error {
		return c.WaitState(ctx, chosen[0], "removed")
	})
	sc.Then(`^the other nodes see (\d+) voters and (\d+) learners in each Raft group$`, func(ctx context.Context, voters, learners int) error {
		others := slices.DeleteFunc(c.Nodes(), func(node int) bool { return slices.Contains(chosen, node) })
		return c.WaitMembers(ctx, "", voters, learners, others...)
	})
	sc.Then(`^the Raft groups led by the other nodes keep their leader and term for (\d+) seconds$`, func(ctx context.Context, seconds int) error {
		return c.CheckLeadershipsKept(ctx, before, chosen, time.Duration(seconds)*time.Second)
	})
	sc.Then(`^the Raft groups keep their leader and term for (\d+) seconds$`, func(ctx context.Context, seconds int) error {
		return c.CheckLeadershipsKept(ctx, before, nil, time.Duration(seconds)*time.Second)
	})
	sc.Then(`^the leader of the (aux|rid|scd) group reports (a|no) lag for that node$`, func(ctx context.Context, group, lag string) error {
		return c.WaitLag(ctx, group, chosen[0], lag == "a")
	})
	sc.Then(`^(that node|the other nodes|the running nodes) (accepts? writes|refuses? requests)$`, func(ctx context.Context, target, answer string) error {
		nodes := chosen
		switch target {
		case "the other nodes":
			nodes = slices.DeleteFunc(c.Nodes(), func(node int) bool { return slices.Contains(chosen, node) })
		case "the running nodes":
			var err error
			nodes, err = c.NodesInState(ctx, "running")
			if err != nil {
				return err
			}
		}
		client, err := workload.NewClient(c)
		if err != nil {
			return err
		}
		if strings.HasPrefix(answer, "accept") {
			return client.WaitWritable(ctx, nodes...)
		}
		return client.CheckRefused(ctx, nodes...)
	})
	sc.Then(`^that node reads (\d+) writes right after the leader of the scd group acknowledged them$`, func(ctx context.Context, count int) error {
		leader, err := c.Leader(ctx, "scd")
		if err != nil {
			return err
		}
		client, err := workload.NewClient(c)
		if err != nil {
			return err
		}
		return client.CheckFreshReads(ctx, chosen[0], leader, count)
	})
	sc.Then(`^the running nodes answer a write within (\d+) seconds$`, func(ctx context.Context, seconds int) error {
		nodes, err := c.NodesInState(ctx, "running")
		if err != nil {
			return err
		}
		client, err := workload.NewClient(c)
		if err != nil {
			return err
		}
		return client.CheckAnswerTime(ctx, time.Duration(seconds)*time.Second, nodes...)
	})
}
