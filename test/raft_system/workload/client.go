// Package workload writes and reads the data of the nodes through the DSS API.
package workload

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/google/uuid"
	"github.com/interuss/dss/test/raft_system/cluster"
)

const (
	// tokenKeyFile is the private key of the public key accepted by the nodes.
	tokenKeyFile = "../../build/test-certs/auth2.key"

	subscriptionsPath = "/dss/v1/subscriptions/"
)

// Client is a client of the DSS API of the nodes.
type Client struct {
	cluster *cluster.Cluster
	token   string
}

// NewClient returns a client of the nodes of c, which signs its own access token.
func NewClient(c *cluster.Cluster) (*Client, error) {
	pem, err := os.ReadFile(tokenKeyFile)
	if err != nil {
		return nil, err
	}
	key, err := jwt.ParseRSAPrivateKeyFromPEM(pem)
	if err != nil {
		return nil, err
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"iss":   "raft_system",
		"sub":   "raft_system",
		"aud":   "localhost",
		"scope": "utm.strategic_coordination",
		"exp":   time.Now().Add(50 * time.Minute).Unix(),
	}).SignedString(key)
	if err != nil {
		return nil, err
	}
	return &Client{cluster: c, token: token}, nil
}

// CreateSubscription creates an SCD subscription on a node and returns its ID.
func (c *Client) CreateSubscription(ctx context.Context, node int) (string, error) {
	body, err := json.Marshal(map[string]any{
		"uss_base_url":                   "https://raft-system.example.com",
		"notify_for_operational_intents": true,
		"extents": map[string]any{
			"volume": map[string]any{
				"outline_circle": map[string]any{
					"center": map[string]any{"lat": 46.5, "lng": 7.5},
					"radius": map[string]any{"value": 50, "units": "M"},
				},
				"altitude_lower": map[string]any{"value": 0, "reference": "W84", "units": "M"},
				"altitude_upper": map[string]any{"value": 300, "reference": "W84", "units": "M"},
			},
			"time_end": map[string]any{"value": time.Now().Add(time.Hour).UTC().Format(time.RFC3339), "format": "RFC3339"},
		},
	})
	if err != nil {
		return "", err
	}
	id := uuid.NewString()
	status, response, err := c.cluster.Do(ctx, node, http.MethodPut, subscriptionsPath+id, c.token, body)
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("node %d answered %d to the creation of a subscription: %s", node, status, response)
	}
	return id, nil
}

// CheckSubscription returns an error unless a node answers with status to the request of an SCD subscription.
func (c *Client) CheckSubscription(ctx context.Context, node int, id string, status int) error {
	got, response, err := c.cluster.Do(ctx, node, http.MethodGet, subscriptionsPath+id, c.token, nil)
	if err != nil {
		return err
	}
	if got != status {
		return fmt.Errorf("node %d answered %d instead of %d to the request of subscription %s: %s", node, got, status, id, response)
	}
	return nil
}
