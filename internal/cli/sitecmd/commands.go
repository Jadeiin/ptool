package sitecmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
)

func Commands(session *app.Session, completions *suggest.Suggestions, requestShutdown func()) []*cobra.Command {
	return []*cobra.Command{
		newBatchdlCommand(session, completions, requestShutdown),
		newDltorrentCommand(session, completions),
		newPublishCommand(session),
		newSearchCommand(session, completions),
		newSitesCommand(),
	}
}
