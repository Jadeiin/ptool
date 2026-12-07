package xseedcmd

import (
	"fmt"

	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/xseed/reseed"
)

func newReseedStatusCommand(session *app.Session) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Show Reseed user status.",
		Long:  `Show Reseed user status.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			if session.Config.Get().ReseedUsername == "" || session.Config.Get().ReseedPassword == "" {
				return fmt.Errorf("you must config reseedUsername & reseedPassword in ptool.toml to use reseed functions")
			}
			httpClient, err := session.HTTPClient()
			if err != nil {
				return err
			}
			log.Debugf("Login to Reseed using username=%s password=%s", session.Config.Get().ReseedUsername, session.Config.Get().ReseedPassword)
			token, err := reseed.Login(httpClient, session.Config.Get().ReseedUsername, session.Config.Get().ReseedPassword)
			if err != nil {
				return err
			}
			fmt.Printf("✓ success logined to Reseed with username %s, acquired token: %s\n",
				session.Config.Get().ReseedUsername, token)
			return nil
		},
	}
}
