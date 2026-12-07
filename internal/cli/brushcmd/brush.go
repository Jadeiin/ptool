package brushcmd

import (
	"fmt"
	"path/filepath"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/brush"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/config"
)

type brushOptions struct {
	session   *app.Session
	addPaused bool
	dryRun    bool
	force     bool
	maxSites  int64
	ordered   bool
}

func newBrushCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &brushOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "brush {client} {site | group}...",
		Short: "Brush sites using client.",
		Long:  `Brush sites using client.`,
		Args:  cobra.MatchAll(cobra.MinimumNArgs(2), cobra.OnlyValidArgs),
		RunE:  c.brush,
	}
	command.Flags().BoolVarP(&c.dryRun, "dry-run", "d", false, "Dry run. Do not actually controlling client")
	command.Flags().BoolVarP(&c.addPaused, "add-paused", "", false, "Add torrents to client in paused state")
	command.Flags().BoolVarP(&c.ordered, "ordered", "", false, "Brush sites provided in order")
	command.Flags().BoolVarP(&c.force, "force", "", false, `Force mode. Ignore "`+config.NOADD_TAG+`" flag tag in client`)
	command.Flags().Int64VarP(&c.maxSites, "max-sites", "", -1, "Allowed max succcess sites number, -1 == no limit")
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			return nil
		}
		if info.LastArgIndex == 1 {
			return completions.ClientArg(info.MatchingPrefix)
		}
		return completions.SiteOrGroupArg(info.MatchingPrefix)
	})
	return command
}

func (c *brushOptions) brush(command *cobra.Command, args []string) error {
	clientName := args[0]
	sitenames := c.session.Config.ParseGroupAndOtherNamesWithoutDeduplicate(args[1:]...)
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return err
	}
	lock, err := c.session.Config.LockConfigDirFile(fmt.Sprintf(config.CLIENT_LOCK_FILE, clientName))
	if err != nil {
		return err
	}
	defer lock.Unlock()
	opts := brush.Options{
		DryRun: c.dryRun, AddPaused: c.addPaused, Ordered: c.ordered, Force: c.force, MaxSites: c.maxSites,
	}
	if c.session.Config.Get().BrushEnableStats {
		opts.StatsFile = filepath.Join(c.session.Config.Dir(), config.STATS_FILENAME)
	}
	return brush.Run(clientInstance, sitenames, opts, c.session.Sites.CreateSite, command.OutOrStdout())
}
