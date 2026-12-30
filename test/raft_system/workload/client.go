// Package workload writes and reads the data of the nodes through the DSS API.
package workload

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/google/uuid"
	"github.com/interuss/dss/test/raft_system/cluster"
)

const (
	// tokenKeyFile is the private key of the public key accepted by the nodes.
	tokenKeyFile = "../../build/test-certs/auth2.key"

	tokenScopes = "utm.strategic_coordination utm.constraint_management utm.constraint_processing " +
		"rid.display_provider rid.service_provider " +
		"interuss.pool_status.read interuss.pool_status.heartbeat.write"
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
		"scope": tokenScopes,
		"exp":   time.Now().Add(50 * time.Minute).Unix(),
	}).SignedString(key)
	if err != nil {
		return nil, err
	}
	return &Client{cluster: c, token: token}, nil
}

// CreateSubscription creates an SCD subscription on a node and returns its ID.
func (c *Client) CreateSubscription(ctx context.Context, node int) (string, error) {
	id := uuid.NewString()
	status, response, err := c.put(ctx, node, scdSubscription, id, "")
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
	got, response, err := c.cluster.Do(ctx, node, http.MethodGet, scdSubscription.path+id, c.token, nil)
	if err != nil {
		return err
	}
	if got != status {
		return fmt.Errorf("node %d answered %d instead of %d to the request of subscription %s: %s", node, got, status, id, response)
	}
	return nil
}

// WaitWritable waits until each of nodes acknowledges a write.
func (c *Client) WaitWritable(ctx context.Context, nodes ...int) error {
	ctx, cancel := context.WithTimeout(ctx, writeTimeout)
	defer cancel()
	for _, node := range nodes {
		for {
			_, err := c.CreateSubscription(ctx, node)
			if err == nil {
				break
			}
			select {
			case <-ctx.Done():
				return err
			case <-time.After(pause):
			}
		}
	}
	return nil
}

// CheckRefused returns an error unless each of nodes answers with a server error to a read and to a write.
func (c *Client) CheckRefused(ctx context.Context, nodes ...int) error {
	for _, node := range nodes {
		status, response, err := c.get(ctx, node, scdSubscription, uuid.NewString())
		if err != nil {
			return err
		}
		if status < 500 {
			return fmt.Errorf("node %d answered %d to a read: %s", node, status, response)
		}
		status, response, err = c.put(ctx, node, scdSubscription, uuid.NewString(), "")
		if err != nil {
			return err
		}
		if status < 500 {
			return fmt.Errorf("node %d answered %d to a write: %s", node, status, response)
		}
	}
	return nil
}

// CheckFreshReads writes count times on writer and returns an error unless node returns each write once it is acknowledged.
func (c *Client) CheckFreshReads(ctx context.Context, node, writer, count int) error {
	for range count {
		id, err := c.CreateSubscription(ctx, writer)
		if err != nil {
			return err
		}
		if err := c.CheckSubscription(ctx, node, id, http.StatusOK); err != nil {
			return err
		}
	}
	return nil
}

// CheckAnswerTime writes on nodes at the same time and returns an error unless each of them answers within limit, whatever the answer.
func (c *Client) CheckAnswerTime(ctx context.Context, limit time.Duration, nodes ...int) error {
	errs := make([]error, len(nodes))
	var writes sync.WaitGroup
	for i, node := range nodes {
		writes.Go(func() {
			start := time.Now()
			_, _, err := c.put(ctx, node, scdSubscription, uuid.NewString(), "")
			elapsed := time.Since(start)
			switch {
			case err != nil:
				errs[i] = fmt.Errorf("node %d did not answer a write: %w", node, err)
			case elapsed > limit:
				errs[i] = fmt.Errorf("node %d answered a write after %s", node, elapsed)
			}
		})
	}
	writes.Wait()
	return errors.Join(errs...)
}

// put creates an object on a node, or updates it if version is not empty, at a random location.
func (c *Client) put(ctx context.Context, node int, k *kind, id, version string) (int, []byte, error) {
	body, err := k.body()
	if err != nil {
		return 0, nil, err
	}
	return c.cluster.Do(ctx, node, http.MethodPut, k.objectPath(id, version), c.token, body)
}

func (c *Client) delete(ctx context.Context, node int, k *kind, id, version string) (int, []byte, error) {
	return c.cluster.Do(ctx, node, http.MethodDelete, k.objectPath(id, version), c.token, nil)
}

func (c *Client) get(ctx context.Context, node int, k *kind, id string) (int, []byte, error) {
	return c.cluster.Do(ctx, node, http.MethodGet, k.objectPath(id, ""), c.token, nil)
}
