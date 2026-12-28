package cluster

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"time"
)

// Paths of the TLS files in the containers.
const (
	tlsDir   = "/raft-tls"
	certFile = "node.crt"
	keyFile  = "node.key"
	caFile   = "ca.crt"
)

// handshakeFailure matches a TLS handshake failure counter in the metrics of a node and captures its reason.
var handshakeFailure = regexp.MustCompile(`(?m)^raft_peer_tls_handshake_failures_total\{.*reason="(\w+)"`)

// caExpiry matches the expiry of a CA in the metrics of a node and captures the name of the CA and its expiry.
var caExpiry = regexp.MustCompile(`(?m)^raft_trusted_ca_not_after_seconds\{.*subject="CN=([^"]+)".*\} (\S+)$`)

// StartTLSNode starts an additional waiting node using mutual TLS. See LaunchTLSNode.
func (c *Cluster) StartTLSNode(ctx context.Context, kind, ca string, trusted []string) error {
	if err := c.LaunchTLSNode(ctx, kind, ca, trusted); err != nil {
		return err
	}
	return c.waitStarted(ctx, len(c.nodes))
}

// LaunchTLSNode launches an additional node using mutual TLS, without waiting for it to start.
// Its certificate is of the given kind and is signed by ca. It trusts the trusted CAs. flags are added to the ones of core-service.
func (c *Cluster) LaunchTLSNode(ctx context.Context, kind, ca string, trusted []string, flags ...string) error {
	tlsFlags := []string{
		"-raft_tls_cert_file", tlsDir + "/" + certFile,
		"-raft_tls_key_file", tlsDir + "/" + keyFile,
		"-raft_tls_ca_file", tlsDir + "/" + caFile,
	}
	if err := c.createNode(ctx, "https", append(tlsFlags, flags...)...); err != nil {
		return err
	}
	node := len(c.nodes)
	if err := c.SetCertificate(ctx, node, kind, ca); err != nil {
		return err
	}
	if err := c.TrustCAs(ctx, node, trusted); err != nil {
		return err
	}
	_, err := docker(ctx, "start", c.nodes[node-1])
	return err
}

// AddExpiredCA creates a CA that has expired. The other CAs are created when they are first used.
func (c *Cluster) AddExpiredCA(name string) (err error) {
	c.cas[name], err = newAuthority(name, time.Now().Add(-time.Minute))
	return err
}

// ca returns the CA with the given name, created if needed.
func (c *Cluster) ca(name string) (*authority, error) {
	if ca, ok := c.cas[name]; ok {
		return ca, nil
	}
	ca, err := newAuthority(name, time.Now().Add(24*time.Hour))
	if err != nil {
		return nil, err
	}
	c.cas[name] = ca
	return ca, nil
}

// SetCertificate replaces the certificate of a node by a new one of the given kind, signed by caName.
func (c *Cluster) SetCertificate(ctx context.Context, node int, kind, caName string) error {
	ca, err := c.ca(caName)
	if err != nil {
		return err
	}
	cert, err := ca.issue(kind, c.nodes[node-1])
	if err != nil {
		return err
	}
	c.expiries[node] = cert.notAfter
	return c.copyTLSFiles(ctx, node, map[string][]byte{certFile: cert.cert, keyFile: cert.key})
}

// TrustCAs replaces the CAs trusted by a node.
func (c *Cluster) TrustCAs(ctx context.Context, node int, names []string) error {
	var bundle []byte
	for _, name := range names {
		ca, err := c.ca(name)
		if err != nil {
			return err
		}
		bundle = append(bundle, ca.pem()...)
	}
	return c.copyTLSFiles(ctx, node, map[string][]byte{caFile: bundle})
}

func (c *Cluster) copyTLSFiles(ctx context.Context, node int, files map[string][]byte) error {
	dir, err := os.MkdirTemp("", network)
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			return err
		}
	}
	_, err = docker(ctx, "cp", dir+"/.", c.nodes[node-1]+":"+tlsDir)
	return err
}

// WaitCertificateExpired waits until the certificate of a node has expired.
func (c *Cluster) WaitCertificateExpired(ctx context.Context, node int) error {
	select {
	case <-time.After(time.Until(c.expiries[node]) + time.Second):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// connect opens a connection from node to the Raft listener of target with curl. args are the arguments of curl related to TLS.
// The result of curl is ignored, the connection being expected to be rejected: see CheckHandshakeFailures.
func (c *Cluster) connect(ctx context.Context, node, target int, scheme string, args ...string) {
	command := append([]string{"exec", "-w", tlsDir, c.nodes[node-1], "curl", "-sS", "--max-time", "5"}, args...)
	_, _ = docker(ctx, append(command, peerURL(scheme, c.nodes[target-1]))...)
}

// ConnectWithoutTLS opens a plaintext connection from node to the Raft listener of target.
func (c *Cluster) ConnectWithoutTLS(ctx context.Context, node, target int) {
	c.connect(ctx, node, target, "http")
}

// ConnectWithoutCertificate opens a TLS connection from node to the Raft listener of target, without a client certificate.
func (c *Cluster) ConnectWithoutCertificate(ctx context.Context, node, target int) {
	c.connect(ctx, node, target, "https", "--cacert", caFile)
}

// ConnectWithTLS12 opens a TLS 1.2 connection from node to the Raft listener of target, with the certificate of node.
func (c *Cluster) ConnectWithTLS12(ctx context.Context, node, target int) {
	c.connect(ctx, node, target, "https", "--tls-max", "1.2", "--cacert", caFile, "--cert", certFile, "--key", keyFile)
}

// CheckHandshakeFailures returns an error unless a node counted TLS handshake failures with reason.
func (c *Cluster) CheckHandshakeFailures(ctx context.Context, node int, reason string) error {
	return waitFor(ctx, func(ctx context.Context) error {
		metrics, err := docker(ctx, "exec", c.nodes[node-1], "curl", "-sS", "--fail", "http://localhost:8079/metrics")
		if err != nil {
			return err
		}
		var reasons []string
		for _, match := range handshakeFailure.FindAllStringSubmatch(metrics, -1) {
			reasons = append(reasons, match[1])
		}
		if !slices.Contains(reasons, reason) {
			return fmt.Errorf("the reasons of the TLS handshake failures of %s are %q, without %q", c.nodes[node-1], reasons, reason)
		}
		return nil
	})
}

// CheckCAExpiry returns an error unless a node reports the expiry of a CA in its metrics.
func (c *Cluster) CheckCAExpiry(ctx context.Context, node int, name string) error {
	metrics, err := docker(ctx, "exec", c.nodes[node-1], "curl", "-sS", "--fail", "http://localhost:8079/metrics")
	if err != nil {
		return err
	}
	expected := c.cas[name].cert.NotAfter.Unix()
	for _, match := range caExpiry.FindAllStringSubmatch(metrics, -1) {
		if match[1] != name {
			continue
		}
		expiry, err := strconv.ParseFloat(match[2], 64)
		if err != nil {
			return err
		}
		if int64(expiry) != expected {
			return fmt.Errorf("%s reports that CA %q expires at %d instead of %d", c.nodes[node-1], name, int64(expiry), expected)
		}
		return nil
	}
	return fmt.Errorf("%s does not report the expiry of CA %q", c.nodes[node-1], name)
}
