package cluster

import (
	"context"
	"fmt"
	"strings"
)

// Addition is a dssctl raft add command running in the background.
type Addition struct {
	// done is closed when the command ends. err is set before that.
	done chan struct{}
	err  error
}

// StartAddition makes a node start adding target to the Raft groups, with flags added to the ones of dssctl raft add.
func (c *Cluster) StartAddition(ctx context.Context, node, target int, flags ...string) *Addition {
	a := &Addition{done: make(chan struct{})}
	go func() {
		defer close(a.done)
		a.err = c.add(ctx, node, target, flags...)
	}()
	return a
}

// Wait waits for the end of the addition and returns its error.
func (a *Addition) Wait() error {
	<-a.done
	return a.err
}

// CheckFailed returns an error unless the addition failed in every Raft group with a message containing reason.
func (a *Addition) CheckFailed(reason string) error {
	return checkRejected(a.Wait(), reason)
}

// AddUntilMember makes a node add target to the Raft groups, again until target is a member of each of them.
func (c *Cluster) AddUntilMember(ctx context.Context, node, target int, flags ...string) error {
	return waitFor(ctx, func(ctx context.Context) error {
		err := c.CheckState(ctx, target, "member")
		if err == nil {
			return nil
		}
		if addErr := c.add(ctx, node, target, flags...); addErr != nil {
			return addErr
		}
		return err
	})
}

func (c *Cluster) add(ctx context.Context, node, target int, flags ...string) error {
	_, err := c.dssctl(ctx, node, append([]string{"add", "--url", c.urls[target-1]}, flags...)...)
	return err
}

// Promote promotes a node to voter in each Raft group.
func (c *Cluster) Promote(ctx context.Context, node int) error {
	_, err := c.dssctl(ctx, node, "promote", "--url", c.urls[node-1])
	return err
}

// CheckDemotionFailed demotes a node and returns an error unless it fails in every Raft group with a message containing reason.
func (c *Cluster) CheckDemotionFailed(ctx context.Context, node int, reason string) error {
	return checkRejected(c.Demote(ctx, node), reason)
}

// checkRejected returns an error unless err, returned by dssctl, contains reason for every Raft group.
func checkRejected(err error, reason string) error {
	if err == nil {
		return fmt.Errorf("the command succeeded instead of failing with %q", reason)
	}
	if count := strings.Count(err.Error(), reason); count != len(raftGroups) {
		return fmt.Errorf("the command failed with %q in %d Raft groups out of %d: %w", reason, count, len(raftGroups), err)
	}
	return nil
}
