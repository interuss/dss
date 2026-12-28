package steps

import (
	"context"
	"regexp"
	"strconv"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

var number = regexp.MustCompile(`\d+`)

func registerBootstrap(sc *godog.ScenarioContext, c *cluster.Cluster) {
	sc.When(`^node (\d+) starts bootstrapping the Raft groups(?: with nodes? (\d.*))?$`, func(ctx context.Context, node int, list string) error {
		var peers []int
		for _, s := range number.FindAllString(list, -1) {
			peer, err := strconv.Atoi(s)
			if err != nil {
				return err
			}
			peers = append(peers, peer)
		}
		c.StartBootstrap(ctx, node, peers...)
		return nil
	})
	sc.When(`^node (\d+) starts bootstrapping the Raft groups with the IP address of node (\d+)$`, func(ctx context.Context, node, peer int) error {
		return c.StartBootstrapWithIP(ctx, node, peer)
	})
	sc.When(`^node (\d+) starts bootstrapping the (aux|rid|scd) group$`, func(ctx context.Context, node int, group string) {
		c.StartGroupBootstrap(ctx, node, group)
	})

	sc.Then(`^the bootstrap of node (\d+) succeeds$`, func(node int) error {
		return c.WaitBootstrap(node)
	})
	sc.Then(`^the bootstrap of node (\d+) fails with "([^"]+)"$`, func(node int, reason string) error {
		return c.CheckBootstrapFailed(node, reason)
	})
	sc.Then(`^(\d+) bootstraps? succeeds?$`, func(count int) error {
		return c.CheckSuccessfulBootstraps(count)
	})
}
