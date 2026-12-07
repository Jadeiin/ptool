package configcmd

import (
	"fmt"
	"path/filepath"

	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
)

func newConfigcmdCreateCommand(session *app.Session) *cobra.Command {
	return &cobra.Command{
		Use:   "create",
		Short: "Create initial pool config file.",
		Long:  `Create initial pool config file.`,
		Args:  cobra.MatchAll(cobra.ExactArgs(0), cobra.OnlyValidArgs),
		RunE: func(cmd *cobra.Command, args []string) error {
			configFile := session.Config.Path()
			if session.InShell && cmd.Flags().Changed("config") {
				path, err := cmd.Flags().GetString("config")
				if err != nil {
					return err
				}
				if !filepath.IsAbs(path) {
					path = filepath.Join(session.Config.Dir(), path)
				}
				configFile = path
			}
			fmt.Printf("Creating config file %s\n", configFile)
			err := session.Config.CreateDefaultConfigAt(configFile)
			if err == nil {
				fmt.Printf("Successfully created config file. Now edit it to add your sites / clients / others.\n")
			}
			return err
		},
	}
}
