package brushcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
)

func Commands(session *app.Session, completions *suggest.Suggestions) []*cobra.Command {
	return []*cobra.Command{
		newBrushCommand(session, completions),
		newDynamicseedingCommand(session, completions),
		newStatscmdCommand(session, completions),
	}
}
