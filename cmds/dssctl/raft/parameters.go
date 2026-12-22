package raft

import (
	"fmt"
	"time"

	"github.com/interuss/dss/cmds/dssctl/raft/raftgroup"
	restapi "github.com/interuss/dss/pkg/api/adminv1"
	"github.com/spf13/cobra"
)

var (
	parametersCmd = &cobra.Command{
		Use:   "parameters",
		Short: "Manage the parameters of the Raft groups, shared by all the nodes of each group",
	}

	getParametersCmd = &cobra.Command{
		Use:   "get",
		Short: "Print the parameters of the Raft groups of the DSS node",
		Long:  "Print the parameters of the Raft groups of the DSS node, all of them unless selected with --groups, as known by the node serving each admin API.",
		RunE:  getParameters,
	}

	setParametersCmd = &cobra.Command{
		Use:   "set",
		Short: "Replace the parameters of the Raft groups of the DSS node",
		Long: `Replace the parameters of the Raft groups of the DSS node, all of them unless selected with --groups.

A request is refused once its timestamp is older than the deduplication window before the newest request applied by
the group. A longer window tolerates more clock drift between the nodes but uses more memory.`,
		RunE: setParameters,
	}

	dedupWindow time.Duration
)

func init() {
	setParametersCmd.Flags().DurationVar(&dedupWindow, "dedup_window", 0, "deduplication window, e.g. 10m (required)")
	cobra.CheckErr(setParametersCmd.MarkFlagRequired("dedup_window"))
	parametersCmd.AddCommand(getParametersCmd, setParametersCmd)
}

func getParameters(cmd *cobra.Command, _ []string) error {
	groups, err := raftgroup.Selected()
	if err != nil {
		return err
	}

	return raftgroup.ForEach(groups, func(g raftgroup.Group) (string, error) {
		parameters, err := g.Parameters(cmd.Context())
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("\n  dedup window: %s", parameters.DedupWindow), nil
	})
}

func setParameters(cmd *cobra.Command, _ []string) error {
	groups, err := raftgroup.Selected()
	if err != nil {
		return err
	}

	return raftgroup.ForEach(groups, func(g raftgroup.Group) (string, error) {
		return fmt.Sprintf("dedup window set to %s", dedupWindow), g.SetParameters(cmd.Context(), &restapi.RaftGroupParameters{DedupWindow: dedupWindow.String()})
	})
}
