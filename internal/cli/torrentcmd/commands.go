package torrentcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
)

func Commands(session *app.Session, completions *suggest.Suggestions) []*cobra.Command {
	return []*cobra.Command{
		newEdittorrentCommand(session, completions),
		newHardlinkCommand(completions),
		newMaketorrentCommand(session, completions),
		newParsetorrentCommand(session, completions),
		newVerifytorrentCommand(session, completions),
	}
}
