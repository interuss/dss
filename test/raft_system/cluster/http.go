package cluster

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// responseEnd separates the responses in the output of curl.
const responseEnd = "\x1e"

// Do sends a request to the DSS API of a node, from its container, and returns the status and the body of the response.
func (c *Cluster) Do(ctx context.Context, node int, method, path, token string, body []byte) (int, []byte, error) {
	// curl is frozen with its node and does not time out by itself.
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	args := []string{"exec", c.nodes[node-1], "curl", "-sS", "--max-time", "15", "-w", "\n%{http_code}",
		"-X", method, "-H", "Authorization: Bearer " + token, "-H", "Content-Type: application/json", "--data", string(body),
		"http://localhost:8080" + path}
	out, err := docker(ctx, args...)
	if err != nil {
		return 0, nil, err
	}
	end := strings.LastIndexByte(out, '\n')
	status, err := strconv.Atoi(out[end+1:])
	if err != nil {
		return 0, nil, fmt.Errorf("no status in the response: %w", err)
	}
	return status, []byte(out[:end]), nil
}

// GetAll sends a GET request to the DSS API of a node for each path, and returns the statuses and the bodies of the responses.
func (c *Cluster) GetAll(ctx context.Context, node int, token string, paths []string) ([]int, []string, error) {
	args := []string{"exec", c.nodes[node-1], "curl", "-sS", "--max-time", "15", "-w", "\n%{http_code}" + responseEnd,
		"-H", "Authorization: Bearer " + token}
	for _, path := range paths {
		args = append(args, "http://localhost:8080"+path)
	}
	out, err := docker(ctx, args...)
	if err != nil {
		return nil, nil, err
	}
	responses := strings.Split(strings.TrimSuffix(out, responseEnd), responseEnd)
	if len(responses) != len(paths) {
		return nil, nil, fmt.Errorf("%s sent %d responses to %d requests", c.nodes[node-1], len(responses), len(paths))
	}
	statuses := make([]int, len(paths))
	bodies := make([]string, len(paths))
	for i, response := range responses {
		end := strings.LastIndexByte(response, '\n')
		if statuses[i], err = strconv.Atoi(response[end+1:]); err != nil {
			return nil, nil, fmt.Errorf("no status in the response: %w", err)
		}
		bodies[i] = response[:end]
	}
	return statuses, bodies, nil
}
