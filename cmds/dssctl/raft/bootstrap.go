package raft

import (
	"fmt"

	"github.com/interuss/dss/cmds/dssctl/raft/raftgroup"
	"github.com/spf13/cobra"
)

var (
	bootstrapCmd = &cobra.Command{
		Use:   "bootstrap",
		Short: "Bootstrap new Raft groups with the DSS node and the nodes at --peers as their initial members",
		Long: `Bootstrap new Raft groups with the DSS node and the nodes at --peers as their initial members, all of them unless
selected with --groups.

The DSS node and the nodes at --peers must be running and waiting, i.e. started with an empty data directory. The DSS
node reads their IDs in each group from the nodes themselves. Bootstrapping returns once a quorum of the initial
members is reachable and a leader is elected. Other nodes can then be added to the groups with dssctl raft add.`,
		RunE: bootstrap,
	}

	bootstrapPeers []string
)

func init() {
	bootstrapCmd.Flags().StringSliceVar(&bootstrapPeers, "peers", nil, "Comma-separated URLs of the other initial members, i.e. their --raft_peer_url")
}

func bootstrap(cmd *cobra.Command, _ []string) error {
	groups, err := raftgroup.Selected()
	if err != nil {
		return err
	}

	return raftgroup.ForEach(groups, func(g raftgroup.Group) (string, error) {
		membership, err := g.Bootstrap(cmd.Context(), bootstrapPeers)
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("bootstrapped with node %s as leader", membership.LeaderId), nil
	})
}
