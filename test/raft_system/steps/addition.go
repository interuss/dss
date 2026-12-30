package steps

import (
	"context"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

func registerAddition(sc *godog.ScenarioContext, c *cluster.Cluster) {
	// additions are the last additions started, by added node.
	additions := map[int]*cluster.Addition{}
	// roleFlags are the flags of dssctl raft add, by role of the added node.
	roleFlags := map[string][]string{
		"a learner":                nil,
		"an auto-promoted learner": {"--auto-promote"},
		"a voter":                  {"--voter"},
	}

	sc.When(`^node (\d+) starts adding node (\d+) as (a learner|an auto-promoted learner|a voter)(?: to the (aux|rid|scd) group)?$`, func(ctx context.Context, node, target int, role, group string) {
		var flags []string
		if group != "" {
			flags = []string{"--groups", group}
		}
		additions[target] = c.StartAddition(ctx, node, target, append(flags, roleFlags[role]...)...)
	})
	sc.When(`^node (\d+) adds node (\d+) as (a learner|an auto-promoted learner|a voter) until it is a member$`, func(ctx context.Context, node, target int, role string) error {
		return c.AddUntilMember(ctx, node, target, roleFlags[role]...)
	})
	sc.When(`^node (\d+) is (promoted|demoted)$`, func(ctx context.Context, node int, change string) error {
		if change == "promoted" {
			return c.Promote(ctx, node)
		}
		return c.Demote(ctx, node)
	})
	sc.When(`^node (\d+) loses its data$`, func(ctx context.Context, node int) error {
		return c.LoseData(ctx, node)
	})

	sc.Then(`^the addition of node (\d+) succeeds$`, func(node int) error {
		return additions[node].Wait()
	})
	sc.Then(`^the addition of node (\d+) fails with "([^"]+)"$`, func(node int, reason string) error {
		return additions[node].CheckFailed(reason)
	})
	sc.Then(`^the demotion of node (\d+) fails with "([^"]+)"$`, func(ctx context.Context, node int, reason string) error {
		return c.CheckDemotionFailed(ctx, node, reason)
	})
	sc.Then(`^nodes? (\d.*) sees? (\d+) voters? and (\d+) learners? in (?:each Raft|the (aux|rid|scd)) group$`, func(ctx context.Context, list string, voters, learners int, group string) error {
		nodes, err := numbers(list)
		if err != nil {
			return err
		}
		return c.WaitMembers(ctx, group, voters, learners, nodes...)
	})
	sc.Then(`^node (\d+) (received a|did not receive any) snapshot of the (aux|rid|scd) group$`, func(ctx context.Context, node int, received, group string) error {
		return c.CheckSnapshot(ctx, node, group, received == "received a")
	})
}
