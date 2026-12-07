package xseedcmd

import (
	"fmt"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/xseed"
)

func newXseedaddCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	var opts xseed.AddOptions
	command := &cobra.Command{
		Use:   "xseedadd {client} {torrentFilename | torrentId | torrentUrl}...",
		Short: "Add xseed torrents to client.",
		Long: fmt.Sprintf(`Add xseed torrents to client.
First arg is client. The following args is the args list.
%s.

For every torrent in the list (the "xseed torrent"), it will try to find the existing target torrent in the client,
and add this torrent to the client as the corresponding xseed torrent of the target torrent.
To be qualified as the target torrent, the existing torrent must have the same contents (name & size of files)
with this xseed torrent, is fullly completed downloaded, and is in seeding state currently.
If no target torrent for a xseed torrent is found in the client, it will NOT add the xseed torrent to client.

If a torrent of the list already exists in client, it will also be skipped.`, constants.HELP_TORRENT_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(2), cobra.OnlyValidArgs),
		RunE: func(command *cobra.Command, args []string) error {
			if opts.RenameAdded && opts.DeleteAdded {
				return fmt.Errorf("--rename-added and --delete-added flags are NOT compatible")
			}
			torrents, stdin, err := cli.ParseTorrentsFromArgs(session.InShell, args[1:])
			if err != nil {
				return err
			}
			env, err := xseedEnv(session, command)
			if err != nil {
				return err
			}
			return xseed.RunAdd(args[0], torrents, stdin, opts, env)
		},
	}
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			return nil
		}
		return suggest.FileArg(info.MatchingPrefix, ".torrent", false)
	})
	command.Flags().BoolVarP(&opts.RenameAdded, "rename-added", "", false,
		"Rename successfully added .torrent file to *"+constants.FILENAME_SUFFIX_ADDED+
			" unless it's name already has that suffix")
	command.Flags().BoolVarP(&opts.DeleteAdded, "delete-added", "", false, "Delete successfully added torrent file")
	command.Flags().BoolVarP(&opts.AddPaused, "add-paused", "", false, "Add xseed torrents to client in paused state")
	command.Flags().BoolVarP(&opts.Check, "check", "", false, "Let client do hash checking when adding xseed torrents")
	command.Flags().BoolVarP(&opts.DryRun, "dry-run", "d", false, "Dry run. Do NOT actually add xseed torrents to client")
	command.Flags().BoolVarP(&opts.ForceLocal, "force-local", "", false, "Force treat all args as local torrent filename")
	command.Flags().StringVarP(&opts.DefaultSite, "site", "", "", "Set default site of torrent url")
	command.Flags().StringVarP(&opts.AddCategory, "add-category", "", "",
		"Manually set category of added xseed torrent. By Default it uses the original torrent's")
	command.Flags().StringVarP(&opts.AddTags, "add-tags", "", "", "Set tags of added xseed torrent (comma-separated)")
	command.Flags().StringVarP(&opts.Category, "category", "", "", constants.HELP_ARG_CATEGORY_XSEED)
	command.Flags().StringVarP(&opts.Tag, "tag", "", "", constants.HELP_ARG_TAG_XSEED)
	command.Flags().StringVarP(&opts.Filter, "filter", "", "", "Only xseed torrents which name contains this")
	return command
}
