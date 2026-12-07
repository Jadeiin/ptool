package configcmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
)

func Commands(session *app.Session) []*cobra.Command {
	return []*cobra.Command{
		newConfigcmdCommand(session),
		newCookiecloudCommand(session),
	}
}
