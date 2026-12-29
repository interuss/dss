package steps

import (
	"context"
	"regexp"
	"strconv"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

var number = regexp.MustCompile(`\d+`)

// numbers returns the numbers of a list such as 1, 2 and 3.
func numbers(list string) ([]int, error) {
	var result []int
	for _, s := range number.FindAllString(list, -1) {
		n, err := strconv.Atoi(s)
		if err != nil {
			return nil, err
		}
		result = append(result, n)
	}
	return result, nil
}

func registerBootstrap(sc *godog.ScenarioContext, c *cluster.Cluster) {
	sc.When(`^node (\d+) starts bootstrapping the Raft groups(?: with nodes? (\d.*))?$`, func(ctx context.Context, node int, list string) error {
		peers, err := numbers(list)
		if err != nil {
			return err
		}
		c.StartBootstrap(ctx, node, peers...)
		return nil
	})
	sc.When(`^node (\d+) starts bootstrapping the Raft groups with the IP address of node (\d+)$`, func(ctx context.Context, node, peer int) error {
		return c.StartBootstrapWithIP(ctx, node, peer)
	})
	sc.When(`^node (\d+) starts bootstrapping the (aux|rid|scd) group(?: with nodes? (\d.*))?$`, func(ctx context.Context, node int, group, list string) error {
		peers, err := numbers(list)
		if err != nil {
			return err
		}
		c.StartGroupBootstrap(ctx, node, group, peers...)
		return nil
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
