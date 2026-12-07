package torrentcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/cli/suggest"
)

func newHardlinkCommand(completions *suggest.Suggestions) *cobra.Command {
	command := &cobra.Command{
		Use:   "hardlink",
		Short: "Hardlink utilities",
		Long:  `Hardlink utilities`,
		Args:  cobra.MatchAll(cobra.ExactArgs(0), cobra.OnlyValidArgs),
	}
	command.AddCommand(
		newHardlinkCpCommand(completions),
		newHardlinkTorrentCommand(completions),
	)
	return command
}
