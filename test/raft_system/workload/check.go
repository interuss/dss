package workload

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	// maxErrors is the number of errors reported by a check.
	maxErrors = 10

	sameDataTimeout = 30 * time.Second
)

// areaQueries are the requests searching objects around areaLat and areaLng.
var areaQueries = []struct{ method, path string }{
	{http.MethodPost, "/dss/v1/subscriptions/query"},
	{http.MethodGet, "/rid/v2/dss/subscriptions?area=" + ridArea},
	{http.MethodGet, "/rid/v2/dss/identification_service_areas?area=" + ridArea},
}

// found is an object found by an area query.
type found struct {
	ID string `json:"id"`
}

// CheckAcknowledged returns an error unless the result of every acknowledged write is on every node. The traffic must be stopped.
func (t *Traffic) CheckAcknowledged(ctx context.Context) error {
	var errs []error
	for _, node := range t.client.cluster.Nodes() {
		statuses, bodies, err := t.readObjects(ctx, node)
		if err != nil {
			return err
		}
		for i, o := range t.objects {
			switch {
			case o.state == present && statuses[i] != http.StatusOK:
				errs = append(errs, fmt.Errorf("node %d answered %d instead of 200 for %s", node, statuses[i], o))
			case o.state == absent && statuses[i] != http.StatusNotFound:
				errs = append(errs, fmt.Errorf("node %d answered %d instead of 404 for %s", node, statuses[i], o))
			case o.state == present && o.version != "":
				version, err := o.kind.version([]byte(bodies[i]))
				if err != nil {
					return err
				}
				if version != o.version {
					errs = append(errs, fmt.Errorf("node %d has version %s instead of %s for %s", node, version, o.version, o))
				}
			}
		}
	}
	return joinErrors(errs)
}

// CheckSameData waits until every node returns the same objects. The traffic must be stopped.
func (t *Traffic) CheckSameData(ctx context.Context) error {
	deadline := time.Now().Add(sameDataTimeout)
	for {
		err := t.compareNodes(ctx)
		if err == nil || time.Now().After(deadline) {
			return err
		}
		time.Sleep(time.Second)
	}
}

// compareNodes returns an error unless every node returns the same objects.
func (t *Traffic) compareNodes(ctx context.Context) error {
	var (
		errs           []error
		firstStatuses  []int
		firstBodies    []string
		firstResults   [][]string
		firstInstances []string
	)
	for _, node := range t.client.cluster.Nodes() {
		statuses, bodies, err := t.readObjects(ctx, node)
		if err != nil {
			return err
		}
		results, err := t.queryArea(ctx, node)
		if err != nil {
			return err
		}
		instances, err := t.readInstances(ctx, node)
		if err != nil {
			return err
		}
		if node == 1 {
			firstStatuses, firstBodies, firstResults, firstInstances = statuses, bodies, results, instances
			continue
		}
		for i, o := range t.objects {
			// The other responses contain a random error ID.
			if statuses[i] != firstStatuses[i] || statuses[i] == http.StatusOK && bodies[i] != firstBodies[i] {
				errs = append(errs, fmt.Errorf("nodes 1 and %d differ for %s: %d %s and %d %s",
					node, o, firstStatuses[i], firstBodies[i], statuses[i], bodies[i]))
			}
		}
		for i, query := range areaQueries {
			if !slices.Equal(results[i], firstResults[i]) {
				errs = append(errs, fmt.Errorf("nodes 1 and %d differ for %s: %v and %v", node, query.path, firstResults[i], results[i]))
			}
		}
		if !slices.Equal(instances, firstInstances) {
			errs = append(errs, fmt.Errorf("nodes 1 and %d differ for the DSS instances: %v and %v", node, firstInstances, instances))
		}
	}
	return joinErrors(errs)
}

// CheckNoStaleRead returns an error if a client read data older than an acknowledged write or than a previous read.
func (t *Traffic) CheckNoStaleRead() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.staleReads) > 0 {
		return fmt.Errorf("%d stale reads:\n%s", len(t.staleReads), strings.Join(t.staleReads[:min(len(t.staleReads), maxErrors)], "\n"))
	}
	return nil
}

// CheckNoFailedWrite returns an error if a write was neither acknowledged nor rejected because of its content.
func (t *Traffic) CheckNoFailedWrite() error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.failedWrites) > 0 {
		return fmt.Errorf("%d failed writes:\n%s", len(t.failedWrites), strings.Join(t.failedWrites[:min(len(t.failedWrites), maxErrors)], "\n"))
	}
	return nil
}

// readObjects reads every object on a node.
func (t *Traffic) readObjects(ctx context.Context, node int) ([]int, []string, error) {
	var paths []string
	for _, o := range t.objects {
		paths = append(paths, o.kind.objectPath(o.id, ""))
	}
	return t.client.cluster.GetAll(ctx, node, t.client.token, paths)
}

// readInstances returns the sorted DSS instances known by a node.
func (t *Traffic) readInstances(ctx context.Context, node int) ([]string, error) {
	status, response, err := t.client.cluster.Do(ctx, node, http.MethodGet, "/aux/v1/pool/dss_instances", t.client.token, nil)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("node %d answered %d to the request of the DSS instances: %s", node, status, response)
	}
	var body struct {
		Instances []json.RawMessage `json:"dss_instances"`
	}
	if err := json.Unmarshal(response, &body); err != nil {
		return nil, err
	}
	var instances []string
	for _, instance := range body.Instances {
		instances = append(instances, string(instance))
	}
	slices.Sort(instances)
	return instances, nil
}

// queryArea returns the sorted IDs of the objects found by each area query on a node.
func (t *Traffic) queryArea(ctx context.Context, node int) ([][]string, error) {
	area := volume(areaLat, areaLng, 3000)
	area["time_end"] = timestamp(time.Now().Add(2 * time.Hour))
	body, err := json.Marshal(map[string]any{"area_of_interest": area})
	if err != nil {
		return nil, err
	}
	var results [][]string
	for _, query := range areaQueries {
		status, response, err := t.client.cluster.Do(ctx, node, query.method, query.path, t.client.token, body)
		if err != nil {
			return nil, err
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("node %d answered %d to %s: %s", node, status, query.path, response)
		}
		var objects struct {
			Subscriptions []found `json:"subscriptions"`
			ServiceAreas  []found `json:"service_areas"`
		}
		if err := json.Unmarshal(response, &objects); err != nil {
			return nil, err
		}
		var ids []string
		for _, o := range append(objects.Subscriptions, objects.ServiceAreas...) {
			ids = append(ids, o.ID)
		}
		slices.Sort(ids)
		results = append(results, ids)
	}
	return results, nil
}

func joinErrors(errs []error) error {
	if len(errs) > maxErrors {
		errs = append(errs[:maxErrors], fmt.Errorf("and %d more", len(errs)-maxErrors))
	}
	return errors.Join(errs...)
}
