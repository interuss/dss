package cluster

import (
	"context"
	"fmt"
	"strconv"
	"strings"
)

// Do sends a request to the DSS API of a node, from its container, and returns the status and the body of the response.
func (c *Cluster) Do(ctx context.Context, node int, method, path, token string, body []byte) (int, []byte, error) {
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
