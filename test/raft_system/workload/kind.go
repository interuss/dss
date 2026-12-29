package workload

import (
	"encoding/json"
	"fmt"
	"maps"
	"math/rand/v2"
	"time"
)

// Center of the area in which the area queries search.
const (
	areaLat = 46.5
	areaLng = 7.5
	ridArea = "46.48,7.48,46.48,7.53,46.53,7.505"
)

// kind is a kind of object of the DSS.
type kind struct {
	name string
	path string
	// key is the field of the responses containing the object.
	key string
	// fields are added to the body of the requests writing an object.
	fields map[string]any
	// entity is whether the object is an entity of SCD, which has a list of extents starting at a given time.
	entity bool
	// queried is whether some of the objects are created in the area of the area queries.
	queried bool
}

var (
	scdSubscription = &kind{
		name:    "SCD subscription",
		path:    "/dss/v1/subscriptions/",
		key:     "subscription",
		fields:  map[string]any{"notify_for_operational_intents": true},
		queried: true,
	}
	kinds = []*kind{
		scdSubscription,
		{
			name:   "operational intent",
			path:   "/dss/v1/operational_intent_references/",
			key:    "operational_intent_reference",
			fields: map[string]any{"state": "Accepted", "key": []string{}},
			entity: true,
		},
		{
			name:   "constraint",
			path:   "/dss/v1/constraint_references/",
			key:    "constraint_reference",
			entity: true,
		},
		{
			name:    "RID subscription",
			path:    "/rid/v2/dss/subscriptions/",
			key:     "subscription",
			queried: true,
		},
		{
			name:    "ISA",
			path:    "/rid/v2/dss/identification_service_areas/",
			key:     "service_area",
			queried: true,
		},
	}
)

func (k *kind) objectPath(id, version string) string {
	if version == "" {
		return k.path + id
	}
	return k.path + id + "/" + version
}

// body returns the body of a request writing an object at a random location.
func (k *kind) body() ([]byte, error) {
	lat, lng := rand.Float64()*160-80, rand.Float64()*340-170
	if k.queried && rand.IntN(5) == 0 {
		lat, lng = areaLat+rand.Float64()*0.01-0.005, areaLng+rand.Float64()*0.01-0.005
	}
	extent := volume(lat, lng, 50)
	body := map[string]any{"uss_base_url": "https://raft-system.example.com", "extents": extent}
	if k.entity {
		extent["time_start"] = timestamp(time.Now())
		body["extents"] = []any{extent}
	}
	maps.Copy(body, k.fields)
	return json.Marshal(body)
}

// version returns the version of the object in a response, which is its OVN if it has one.
func (k *kind) version(response []byte) (string, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(response, &fields); err != nil {
		return "", err
	}
	// The version of an entity is a number, which is not used.
	var object struct {
		OVN     string `json:"ovn"`
		Version any    `json:"version"`
	}
	if err := json.Unmarshal(fields[k.key], &object); err != nil {
		return "", err
	}
	if k.entity {
		return object.OVN, nil
	}
	version, ok := object.Version.(string)
	if !ok {
		return "", fmt.Errorf("no version in the %s: %s", k.name, response)
	}
	return version, nil
}

func volume(lat, lng, radius float64) map[string]any {
	return map[string]any{
		"volume": map[string]any{
			"outline_circle": map[string]any{
				"center": map[string]any{"lat": lat, "lng": lng},
				"radius": map[string]any{"value": radius, "units": "M"},
			},
			"altitude_lower": map[string]any{"value": 0, "reference": "W84", "units": "M"},
			"altitude_upper": map[string]any{"value": 300, "reference": "W84", "units": "M"},
		},
		"time_end": timestamp(time.Now().Add(time.Hour)),
	}
}

func timestamp(t time.Time) map[string]any {
	return map[string]any{"value": t.UTC().Format(time.RFC3339), "format": "RFC3339"}
}
