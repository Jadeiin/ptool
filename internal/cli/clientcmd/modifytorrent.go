package clientcmd

import (
	"fmt"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/util"
)

type modifytorrentOptions struct {
	session          *app.Session
	addTags          string
	category         string
	filter           string
	ratioLimit       float64
	removeTags       string
	seedingTimeLimit int64
	setCategory      string
	setSavePath      string
	tag              string
}

func newModifytorrentCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &modifytorrentOptions{
		session: session,
	}
	command := &cobra.Command{
		Use: `modifytorrent {client} [...modifying_flags] ` +
			`[--category category] [--tag tag] [--filter filter] [infoHash]...`,
		Aliases: []string{"modify", "modifytorrents", "setsharelimits"}, // integrate former "setsharelimits" cmd
		Short:   "Modify torrents in client.",
		Long: fmt.Sprintf(`Modify torrents in client.
Change their category / save-path / tags, etc...

Note: this command is NOT about editing ".torrent" (metainfo) files in disk.
To do that, use "edittorrent" command instead.

%s.

Available "modifying" flags (at least one of them must be set):
* --set-category
* --set-save-path
* --add-tags
* --remove-tags.
* --ratio-limit : Set torrent ratio share limit. qb ratioLimit.
  For now, -2 means the global limit should be used, -1 means no limit.
* --seeding-time-limit : Set torrent seeding time share limit. qb seedingTimeLimit (but in seconds instead of minutes).
  For now, -2 means the global limit should be used, -1 means no limit.`, constants.HELP_INFOHASH_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.modifytorrent,
	}
	command.Flags().Int64VarP(&c.seedingTimeLimit, "seeding-time-limit", "", 0,
		`(qBittorrent only) If != 0, set seeding time share limit of torrents. `+
			`Positive value: the max amount of time (seconds) the torrent should be seeded. `+
			`Negative value has special meaning`)
	command.Flags().Float64VarP(&c.ratioLimit, "ratio-limit", "", 0,
		`(qBittorrent only) If != 0, set ratio share limit of torrents. `+
			`Positive value: the max ratio (Up/Dl) the torrent should be seeded until. Negative value has special meaning`)
	command.Flags().StringVarP(&c.filter, "filter", "", "", constants.HELP_ARG_FILTER_TORRENT)
	command.Flags().StringVarP(&c.category, "category", "", "", constants.HELP_ARG_CATEGORY)
	command.Flags().StringVarP(&c.tag, "tag", "", "", constants.HELP_ARG_TAG)
	command.Flags().StringVarP(&c.setCategory, "set-category", "", "", `Modify category of torrents. `+
		`To make torrents become uncategorized, set it to "`+constants.NONE+`"`)
	command.Flags().StringVarP(&c.setSavePath, "set-save-path", "", "", "Modify save path of torrents")
	command.Flags().StringVarP(&c.addTags, "add-tags", "", "", "Add tags to torrent (comma-separated)")
	command.Flags().StringVarP(&c.removeTags, "remove-tags", "", "", "Remove tags from torrent (comma-separated)")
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
		return completions.InfoHashOrFilterArg(info.MatchingPrefix, info.Args[1])
	})
	return command
}

func (c *modifytorrentOptions) modifytorrent(cmd *cobra.Command, args []string) error {
	if util.CountNonZeroVariables(c.setCategory, c.setSavePath, c.addTags, c.removeTags, c.seedingTimeLimit, c.ratioLimit) == 0 {
		return fmt.Errorf(`at least one modifying flag must be provided`)
	}
	clientName := args[0]
	infoHashes := args[1:]
	if c.category == "" && c.tag == "" && c.filter == "" {
		if _infoHashes, err := cli.ParseInfoHashesFromArgs(c.session.InShell, infoHashes); err != nil {
			return err
		} else {
			infoHashes = _infoHashes
		}
	}
	addTagsList := util.SplitCsv(c.addTags)
	removeTagsList := util.SplitCsv(c.removeTags)
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}

	infoHashes, err = client.SelectTorrents(clientInstance, c.category, c.tag, c.filter, infoHashes...)
	if err != nil {
		return err
	}

	if c.setCategory != "" {
		if infoHashes == nil {
			err = clientInstance.SetAllTorrentsCatetory(c.setCategory)
			if err != nil {
				return err
			}
		} else if len(infoHashes) > 0 {
			err = clientInstance.SetTorrentsCatetory(infoHashes, c.setCategory)
			if err != nil {
				return err
			}
		}
	}

	if c.setSavePath != "" {
		if infoHashes == nil {
			err = clientInstance.SetAllTorrentsSavePath(c.setSavePath)
			if err != nil {
				return err
			}
		} else if len(infoHashes) > 0 {
			err = clientInstance.SetTorrentsSavePath(infoHashes, c.setSavePath)
			if err != nil {
				return err
			}
		}
	}

	if len(addTagsList) > 0 {
		if infoHashes == nil {
			err = clientInstance.AddTagsToAllTorrents(addTagsList)
			if err != nil {
				return err
			}
		} else if len(infoHashes) > 0 {
			err = clientInstance.AddTagsToTorrents(infoHashes, addTagsList)
			if err != nil {
				return err
			}
		}
	}

	if len(removeTagsList) > 0 {
		if infoHashes == nil {
			err = clientInstance.RemoveTagsFromAllTorrents(removeTagsList)
			if err != nil {
				return err
			}
		} else if len(infoHashes) > 0 {
			err = clientInstance.RemoveTagsFromTorrents(infoHashes, removeTagsList)
			if err != nil {
				return err
			}
		}
	}

	if c.seedingTimeLimit != 0 || c.ratioLimit != 0 {
		if infoHashes == nil {
			err = clientInstance.SetAllTorrentsShareLimits(c.ratioLimit, c.seedingTimeLimit)
			if err != nil {
				return err
			}
		} else if len(infoHashes) > 0 {
			err = clientInstance.SetTorrentsShareLimits(infoHashes, c.ratioLimit, c.seedingTimeLimit)
			if err != nil {
				return err
			}
		}
	}

	return nil
}
