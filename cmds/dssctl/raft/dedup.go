package raft

import (
	"fmt"
	"time"

	"github.com/interuss/dss/cmds/dssctl/raft/raftgroup"
	"github.com/spf13/cobra"
)

var (
	dedupWindowCmd = &cobra.Command{
		Use:   "dedup-window",
		Short: "Change the deduplication window of the Raft groups of the DSS node",
		Long: `Change the deduplication window of the Raft groups of the DSS node, all of them unless selected with --groups.

A request is refused once its timestamp is older than this window before the newest request applied by the group.
A longer window tolerates more clock drift between the nodes but uses more memory. The window is shared by all the
nodes of a group.`,
		RunE: setDedupWindow,
	}

	dedupWindow time.Duration
)

func init() {
	dedupWindowCmd.Flags().DurationVar(&dedupWindow, "window", 0, "deduplication window, e.g. 10m (required)")
	cobra.CheckErr(dedupWindowCmd.MarkFlagRequired("window"))
}

func setDedupWindow(cmd *cobra.Command, _ []string) error {
	groups, err := raftgroup.Selected()
	if err != nil {
		return err
	}

	return raftgroup.ForEach(groups, func(g raftgroup.Group) (string, error) {
		return fmt.Sprintf("deduplication window set to %s", dedupWindow), g.SetDedupWindow(cmd.Context(), dedupWindow)
	})
}
