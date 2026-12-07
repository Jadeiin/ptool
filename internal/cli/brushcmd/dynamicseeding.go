package brushcmd

import (
	"fmt"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/brush"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/config"
)

type dynamicseedingOptions struct {
	session *app.Session
	dryRun  bool
}

func newDynamicseedingCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &dynamicseedingOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "dynamicseeding {client} {site}",
		Short: "Dynamic seeding torrents of sites.",
		Long:  `Dynamic seeding torrents of sites.`,
		Args:  cobra.MatchAll(cobra.ExactArgs(2), cobra.OnlyValidArgs),
		RunE:  c.dynamicseeding,
	}
	command.Flags().BoolVarP(&c.dryRun, "dry-run", "d", false,
		"Dry run. Do NOT actually add or delete torrent to / from client")
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			return nil
		}
		switch info.LastArgIndex {
		case 1:
			return completions.ClientArg(info.MatchingPrefix)
		case 2:
			return completions.SiteArg(info.MatchingPrefix)
		default:
			return nil
		}
	})
	return command
}

func (c *dynamicseedingOptions) dynamicseeding(cmd *cobra.Command, args []string) (err error) {
	clientName := args[0]
	sitename := args[1]
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	lock, err := c.session.Config.LockConfigDirFile(fmt.Sprintf(config.CLIENT_LOCK_FILE, clientName))
	if err != nil {
		return err
	}
	defer lock.Unlock()
	siteInstance, err := c.session.Sites.CreateSite(sitename)
	if err != nil {
		return fmt.Errorf("failed to create site: %w", err)
	}
	return brush.RunDynamic(clientInstance, siteInstance, sitename, c.session.Config.Dir(), c.dryRun, cmd.OutOrStdout())
}
