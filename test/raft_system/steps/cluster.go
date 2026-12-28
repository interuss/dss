package steps

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
	"github.com/interuss/dss/test/raft_system/workload"
)

var number = regexp.MustCompile(`\d+`)

// Initialize registers the steps for a scenario, which gets its own cluster.
func Initialize(sc *godog.ScenarioContext) {
	var (
		c      *cluster.Cluster
		client *workload.Client
		// subscription is the ID of the last subscription created by a client.
		subscription string
		// knownBugSeen is whether the scenario is tagged @known_bug and failed.
		knownBugSeen bool
	)

	sc.Given(`^a cluster of (\d+) nodes$`, func(ctx context.Context, size int) (err error) {
		c, err = cluster.New(ctx, size)
		return err
	})
	sc.Given(`^(\d+) waiting nodes?$`, func(ctx context.Context, size int) (err error) {
		c, err = cluster.Start(ctx, size)
		return err
	})
	sc.Given(`^a waiting node with cluster ID (\d+)$`, func(ctx context.Context, clusterID string) error {
		return c.StartNode(ctx, "-raft_cluster_id", clusterID)
	})

	sc.When(`^node (\d+) is stopped$`, func(ctx context.Context, node int) error {
		return c.StopNode(ctx, node)
	})
	sc.When(`^node (\d+) is restarted$`, func(ctx context.Context, node int) error {
		return c.RestartNode(ctx, node)
	})
	sc.When(`^node (\d+) cannot reach node (\d+)$`, func(ctx context.Context, node, target int) error {
		return c.Block(ctx, node, target)
	})
	sc.When(`^node (\d+) can reach node (\d+) again$`, func(ctx context.Context, node, target int) error {
		return c.Unblock(ctx, node, target)
	})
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

	sc.Then(`^node (\d+) is (?:a )?(waiting|member) in each Raft group$`, func(ctx context.Context, node int, state string) error {
		return c.CheckState(ctx, node, state)
	})
	sc.Then(`^(\d+) nodes? (?:is|are) waiting in each Raft group$`, func(ctx context.Context, count int) error {
		return c.CheckStateCount(ctx, count, "waiting")
	})
	sc.Then(`^node (\d+) has its initial IDs$`, func(ctx context.Context, node int) error {
		return c.CheckInitialIDs(ctx, node)
	})

	sc.Then(`^every node is healthy$`, func(ctx context.Context) error {
		return c.WaitHealthy(ctx, len(c.Nodes()))
	})
	sc.Then(`^(\d+) nodes? (?:is|are) healthy$`, func(ctx context.Context, count int) error {
		return c.WaitHealthy(ctx, count)
	})
	sc.Then(`^node (\d+) is not healthy$`, func(ctx context.Context, node int) error {
		return c.CheckNotHealthy(ctx, node)
	})

	sc.Then(`^every node sees the same (\d+) voters? in each Raft group$`, func(ctx context.Context, count int) error {
		return c.CheckVoters(ctx, count, c.Nodes()...)
	})
	sc.Then(`^every healthy node sees the same (\d+) voters? in each Raft group$`, func(ctx context.Context, count int) error {
		healthy, _ := c.HealthyNodes(ctx)
		return c.CheckVoters(ctx, count, healthy...)
	})
	sc.Then(`^every node sees the same leader in each Raft group$`, func(ctx context.Context) error {
		return c.CheckSameLeader(ctx)
	})

	sc.When(`^a client creates a subscription on node (\d+)$`, func(ctx context.Context, node int) (err error) {
		client, err = workload.NewClient(c)
		if err != nil {
			return err
		}
		subscription, err = client.CreateSubscription(ctx, node)
		return err
	})
	sc.Then(`^the subscription is on node (\d+)$`, func(ctx context.Context, node int) error {
		return client.CheckSubscription(ctx, node, subscription, http.StatusOK)
	})
	sc.Then(`^the subscription is not on node (\d+)$`, func(ctx context.Context, node int) error {
		return client.CheckSubscription(ctx, node, subscription, http.StatusNotFound)
	})

	// A scenario tagged @known_bug is skipped if it fails, and fails if it passes.
	sc.After(func(ctx context.Context, scenario *godog.Scenario, err error) (context.Context, error) {
		if knownBugSeen {
			return ctx, nil
		}
		for _, tag := range scenario.Tags {
			if tag.Name != "@known_bug" {
				continue
			}
			if err == nil {
				return ctx, errors.New("known bug fixed, remove the @known_bug tag")
			}
			knownBugSeen = true
			godog.Logf(ctx, "known bug: %v", err)
			return ctx, godog.ErrSkip
		}
		return ctx, nil
	})
	sc.After(func(ctx context.Context, _ *godog.Scenario, _ error) (context.Context, error) {
		return ctx, cluster.Remove(ctx)
	})
}
