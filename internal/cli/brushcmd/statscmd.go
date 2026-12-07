package brushcmd

import (
	"fmt"
	"path/filepath"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/brush/stats"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/config"
)

type statscmdOptions struct {
	session       *app.Session
	statsFilename string
}

func newStatscmdCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &statscmdOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "stats [clients]... [flags]",
		Short: "Show client brushing traffic statistics.",
		Long: `Show client brushing traffic statistics.
Only torrents added by ptool (of this machine) will be counted.
The traffic info of a torrent will ONLY be recorded when it's been DELETED from the client.
To use this command, enable the statistics feature by adding the "brushEnableStats = true"
line to ptool.toml config file.`,
		RunE: c.statscmd,
	}
	command.Flags().StringVarP(&c.statsFilename, "stats-file", "", "",
		"Manually specify stats file ("+config.STATS_FILENAME+") path")
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 || info.LastArgIsFlag {
			return nil
		}
		return completions.ClientArg(info.MatchingPrefix)
	})

	return command
}

func (c *statscmdOptions) statscmd(cmd *cobra.Command, args []string) error {
	clientnames := args
	if !c.session.Config.Get().BrushEnableStats {
		return fmt.Errorf("statistics feature is NOT enabled currently. " +
			"To enable it, add the \"brushEnableStats = true\" line to the top of ptool.toml config file. " +
			"It will use the \"ptool_stats.txt\" (in the same dir of ptool.toml file) as the statistics data file")
	}
	filename := c.statsFilename
	if filename == "" {
		filename = filepath.Join(c.session.Config.Dir(), config.STATS_FILENAME)
	}
	statDb, err := stats.NewDb(filename)
	if err != nil {
		return fmt.Errorf("failed to create stats db: %w", err)
	}
	defer statDb.Close()
	if len(clientnames) == 0 {
		statDb.ShowTrafficStats(cmd.OutOrStdout(), "")
		return nil
	}

	doneFlag := map[string]bool{}
	for i, clientname := range clientnames {
		if clientname == "_" || doneFlag[clientname] {
			continue
		}
		doneFlag[clientname] = true
		if i > 0 {
			fmt.Fprintln(cmd.OutOrStdout())
		}
		statDb.ShowTrafficStats(cmd.OutOrStdout(), clientname)
	}
	return nil
}
