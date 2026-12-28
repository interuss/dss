package steps

import (
	"context"
	"regexp"
	"strings"

	"github.com/cucumber/godog"
	"github.com/interuss/dss/test/raft_system/cluster"
)

var quoted = regexp.MustCompile(`"([^"]+)"`)

// names returns the quoted names of a list such as "A", "B" and "C".
func names(list string) []string {
	var result []string
	for _, match := range quoted.FindAllStringSubmatch(list, -1) {
		result = append(result, match[1])
	}
	return result
}

func registerTLS(sc *godog.ScenarioContext, c *cluster.Cluster) {
	sc.Given(`^an expired CA "([^"]+)"$`, func(name string) error {
		return c.AddExpiredCA(name)
	})
	sc.Given(`^a waiting node with an? ([\w -]+) certificate from CA "([^"]+)", trusting CAs? (.+)$`, func(ctx context.Context, kind, ca, trusted string) error {
		return c.StartTLSNode(ctx, kind, ca, names(trusted))
	})
	sc.Given(`^(\d+) waiting nodes with an? ([\w -]+) certificate from CA "([^"]+)", trusting CAs? (.+)$`, func(ctx context.Context, count int, kind, ca, trusted string) error {
		for range count {
			if err := c.StartTLSNode(ctx, kind, ca, names(trusted)); err != nil {
				return err
			}
		}
		return nil
	})

	sc.When(`^a node starts with an? ([\w -]+) certificate from CA "([^"]+)", trusting CA "([^"]+)", and the flags "([^"]*)"$`, func(ctx context.Context, kind, ca, trusted, flags string) error {
		return c.LaunchTLSNode(ctx, kind, ca, []string{trusted}, strings.Fields(flags)...)
	})
	sc.When(`^node (\d+) gets an? ([\w -]+) certificate from CA "([^"]+)"$`, func(ctx context.Context, node int, kind, ca string) error {
		return c.SetCertificate(ctx, node, kind, ca)
	})
	sc.When(`^every node gets an? ([\w -]+) certificate from CA "([^"]+)"$`, func(ctx context.Context, kind, ca string) error {
		for _, node := range c.Nodes() {
			if err := c.SetCertificate(ctx, node, kind, ca); err != nil {
				return err
			}
		}
		return nil
	})
	sc.When(`^every node trusts CAs? (.+)$`, func(ctx context.Context, trusted string) error {
		for _, node := range c.Nodes() {
			if err := c.TrustCAs(ctx, node, names(trusted)); err != nil {
				return err
			}
		}
		return nil
	})
	sc.When(`^the certificate of node (\d+) expires$`, func(ctx context.Context, node int) error {
		return c.WaitCertificateExpired(ctx, node)
	})

	sc.When(`^node (\d+) connects to node (\d+) without TLS$`, func(ctx context.Context, node, target int) {
		c.ConnectWithoutTLS(ctx, node, target)
	})
	sc.When(`^node (\d+) connects to node (\d+) without a certificate$`, func(ctx context.Context, node, target int) {
		c.ConnectWithoutCertificate(ctx, node, target)
	})
	sc.When(`^node (\d+) connects to node (\d+) with TLS 1\.2$`, func(ctx context.Context, node, target int) {
		c.ConnectWithTLS12(ctx, node, target)
	})

	sc.Then(`^node (\d+) counts "([^"]+)" handshake failures$`, func(ctx context.Context, node int, reason string) error {
		return c.CheckHandshakeFailures(ctx, node, reason)
	})
	sc.Then(`^node (\d+) reports the expiry of CA "([^"]+)"$`, func(ctx context.Context, node int, name string) error {
		return c.CheckCAExpiry(ctx, node, name)
	})
}
