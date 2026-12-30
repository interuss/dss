package cluster

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"sync"
	"time"
)

const metricsTimeout = 2 * time.Second

// leaderMetric matches a Raft group led by a node in its metrics and captures the group.
var leaderMetric = regexp.MustCompile(`(?m)^raft_is_leader\{.*group="(\w+)".*\} 1$`)

// LeaderWatch records the leaders of the Raft groups until it is stopped.
type LeaderWatch struct {
	cluster  *Cluster
	stop     chan struct{}
	stopOnce sync.Once
	done     chan struct{}
	// leaders are the nodes that reported to be the leader of a Raft group, by group and term.
	leaders map[string]map[int]int
	errs    []error
}

// WatchLeaders starts recording the leaders of the Raft groups.
func (c *Cluster) WatchLeaders(ctx context.Context) *LeaderWatch {
	w := &LeaderWatch{cluster: c, stop: make(chan struct{}), done: make(chan struct{}), leaders: map[string]map[int]int{}}
	for _, group := range raftGroups {
		w.leaders[group] = map[int]int{}
	}
	go func() {
		defer close(w.done)
		for {
			for _, node := range c.Nodes() {
				w.record(ctx, node)
			}
			select {
			case <-w.stop:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()
	return w
}

// record records the Raft groups led by a node. A node that does not answer is ignored.
func (w *LeaderWatch) record(ctx context.Context, node int) {
	ctx, cancel := context.WithTimeout(ctx, metricsTimeout)
	defer cancel()
	metrics, err := w.cluster.metrics(ctx, node)
	if err != nil {
		return
	}
	for _, match := range leaderMetric.FindAllStringSubmatch(metrics, -1) {
		group := match[1]
		term, err := findTerm(metrics, group)
		if err != nil {
			w.errs = append(w.errs, err)
			continue
		}
		if leader, ok := w.leaders[group][term]; ok && leader != node {
			w.errs = append(w.errs, fmt.Errorf("%s and %s were both the leader of the %s group in term %d",
				w.cluster.nodes[leader-1], w.cluster.nodes[node-1], group, term))
		}
		w.leaders[group][term] = node
	}
}

// Stop stops recording the leaders.
func (w *LeaderWatch) Stop() {
	w.stopOnce.Do(func() { close(w.stop) })
	<-w.done
}

// CheckSingleLeaders stops the watch and returns an error unless each Raft group had a single leader in each term.
func (w *LeaderWatch) CheckSingleLeaders() error {
	w.Stop()
	for group, leaders := range w.leaders {
		if len(leaders) == 0 {
			w.errs = append(w.errs, fmt.Errorf("no node was the leader of the %s group", group))
		}
	}
	return errors.Join(w.errs...)
}

// WaitLeader waits until a node is the leader of a Raft group.
func (c *Cluster) WaitLeader(ctx context.Context, node int, group string) error {
	return waitFor(ctx, func(ctx context.Context) error {
		leader, err := c.Leader(ctx, group)
		if err != nil {
			return err
		}
		if leader != node {
			return fmt.Errorf("the leader of the %s group is %s instead of %s", group, c.nodes[leader-1], c.nodes[node-1])
		}
		return nil
	})
}

// WaitNotLeader waits until a node reports that it leads no Raft group.
func (c *Cluster) WaitNotLeader(ctx context.Context, node int) error {
	return waitFor(ctx, func(ctx context.Context) error {
		metrics, err := c.metrics(ctx, node)
		if err != nil {
			return err
		}
		if match := leaderMetric.FindStringSubmatch(metrics); match != nil {
			return fmt.Errorf("%s is still the leader of the %s group", c.nodes[node-1], match[1])
		}
		return nil
	})
}
