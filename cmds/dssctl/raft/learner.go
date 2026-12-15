package raft

import (
	"fmt"

	"github.com/interuss/dss/cmds/dssctl/raft/raftgroup"
	"github.com/spf13/cobra"
)

var (
	promoteCmd = &cobra.Command{
		Use:   "promote",
		Short: "Promote a learner to voter in the Raft groups of the DSS node",
		Long:  "Promote a learner to voter in the Raft groups of the DSS node, all of them unless selected with --groups.",
		RunE:  func(cmd *cobra.Command, _ []string) error { return setLearner(cmd, false) },
	}

	demoteCmd = &cobra.Command{
		Use:   "demote",
		Short: "Demote a voter to learner in the Raft groups of the DSS node",
		Long: `Demote a voter to learner in the Raft groups of the DSS node, all of them unless selected with --groups.

A voter cannot be demoted if the group would be left with fewer than 3 voters. A demoted leader steps down.`,
		RunE: func(cmd *cobra.Command, _ []string) error { return setLearner(cmd, true) },
	}

	learnerURL string
)

func init() {
	for _, cmd := range []*cobra.Command{promoteCmd, demoteCmd} {
		cmd.Flags().StringVar(&learnerURL, "url", "", "URL of the node, i.e. its --raft_peer_url (required)")
		cobra.CheckErr(cmd.MarkFlagRequired("url"))
	}
}

func setLearner(cmd *cobra.Command, learner bool) error {
	groups, err := raftgroup.Selected()
	if err != nil {
		return err
	}

	return raftgroup.ForEach(groups, func(g raftgroup.Group) (string, error) {
		nodeID, err := memberID(cmd.Context(), g, learnerURL)
		if err != nil {
			return "", err
		}

		if err := g.SetLearner(cmd.Context(), nodeID, learner); err != nil {
			return "", err
		}
		if learner {
			return fmt.Sprintf("demoted node %s to learner", nodeID), nil
		}
		return fmt.Sprintf("promoted node %s to voter", nodeID), nil
	})
}
