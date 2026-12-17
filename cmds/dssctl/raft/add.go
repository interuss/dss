package raft

import (
	"fmt"

	"github.com/interuss/dss/cmds/dssctl/raft/raftgroup"
	restapi "github.com/interuss/dss/pkg/api/adminv1"
	"github.com/spf13/cobra"
)

var (
	addCmd = &cobra.Command{
		Use:   "add",
		Short: "Add a node to the Raft groups of the DSS node",
		Long: `Add a node to the Raft groups of the DSS node, all of them unless selected with --groups.

The node to add must be running and waiting, i.e. started with an empty data directory. The DSS node reads its ID in
each group from the node itself, at --url.

The node is added as a learner: it receives the log and serves requests, but does not count in the quorum of the
group, until promoted with dssctl raft promote. With --auto-promote, the learner promotes itself to voter once it has
caught up with the leader, and the command returns as soon as it is added. With --voter, it is added as a voter and
counts in the quorum as soon as it is added.

With --replace, the node replaces the member at --url, typically after it lost its data directory and restarted with a
new ID. The node is added with the requested role, and removes the replaced member itself once the group keeps at least
3 voters without it, e.g. once the node is promoted.`,
		RunE: add,
	}

	addURL         string
	addVoter       bool
	addAutoPromote bool
	addReplace     bool
)

func init() {
	addCmd.Flags().StringVar(&addURL, "url", "", "URL of the node to add, i.e. its --raft_peer_url (required)")
	addCmd.Flags().BoolVar(&addVoter, "voter", false, "Add the node as a voter rather than as a learner")
	addCmd.Flags().BoolVar(&addAutoPromote, "auto-promote", false, "Add the node as a learner which promotes itself to voter once caught up")
	addCmd.Flags().BoolVar(&addReplace, "replace", false, "Replace the member at --url, whose node lost its data directory")
	cobra.CheckErr(addCmd.MarkFlagRequired("url"))
	addCmd.MarkFlagsMutuallyExclusive("voter", "auto-promote")
}

func add(cmd *cobra.Command, _ []string) error {
	groups, err := raftgroup.Selected()
	if err != nil {
		return err
	}

	return raftgroup.ForEach(groups, func(g raftgroup.Group) (string, error) {
		node, err := g.AddNode(cmd.Context(), restapi.CreateRaftGroupMemberParameters{Url: addURL, Learner: new(!addVoter), AutoPromote: &addAutoPromote, Replace: &addReplace})
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("added node %s (%s) as %s", node.Id, node.Url, nodeRole(node)), nil
	})
}
