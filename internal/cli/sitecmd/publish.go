package sitecmd

import (
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/site/workflow"
)

func newPublishCommand(session *app.Session) *cobra.Command {
	var opts workflow.PublishOptions
	command := &cobra.Command{
		Use:   "publish --site {site} { --content-path {content-path} | --save-path {save-path} } --client {client}",
		Short: "Publish (upload) torrent to site.",
		Long:  `Publish (upload) torrent to site.`,
		Args:  cobra.MatchAll(cobra.ExactArgs(0), cobra.OnlyValidArgs),
		RunE: func(command *cobra.Command, args []string) error {
			publisher := workflow.Publisher{PublishOptions: opts, Sites: session.Sites, Clients: session.Clients, Output: command.OutOrStdout()}
			return publisher.Run(args)
		},
	}
	command.Flags().BoolVarP(&opts.AddPaused, "add-paused", "", false,
		`Used with "--client {client}". Add published torrents to client in paused state`)
	command.Flags().BoolVarP(&opts.NoCover, "no-cover", "", false,
		`Do not use and upload "cover.<webp/png/jpg>" file to site images server`)
	command.Flags().BoolVarP(&opts.DoCheck, "check", "", false,
		"Do full torrent hashing check with disk contents if .torrent already exists")
	command.Flags().BoolVarP(&opts.SkipCheck, "skip-check", "", false,
		"Skip checking torrent hash with disk contents if .torrent already exists")
	command.Flags().BoolVarP(&opts.DryRun, "dry-run", "d", false, "Dry run. Do NOT actually upload torrent to site")
	command.Flags().BoolVarP(&opts.CheckExisting, "check-existing", "", false,
		"Check whether same contents torrent already exists in site before publishing")
	command.Flags().BoolVarP(&opts.ShowJson, "json", "", false, "Show output in json format")
	command.Flags().Int64VarP(&opts.MaxTorrents, "max-torrents", "", -1,
		"Number limit of (successfully) published torrents. -1 == no limit")
	command.Flags().Int64VarP(&opts.MaxPublishingTorrents, "max-publishing-torrents", "", -1,
		"Number limit of publishing torrents. -1 == no limit")
	command.Flags().StringVarP(&opts.AddCategory, "add-category", "", config.SEEDING_CAT,
		`Used with "--client {client}". Set category of published torrents in BitTorrent client`)
	command.Flags().StringVarP(&opts.AddTagsStr, "add-tags", "", "",
		`Used with "--client {client}". Add tags to published torrent in BitTorrent client (comma-separated)`)
	command.Flags().StringVarP(&opts.MaxTotalSizeStr, "max-total-size", "", "-1",
		"Will at most publish torrents with total contents size of this value. -1 == no limit")
	command.Flags().StringVarP(&opts.MustTag, "must-tag", "", "", "Comma-separated tag list. "+
		`If set, only content folders which tags contains any one in the list will be published`)
	command.Flags().StringVarP(&opts.MinTorrentSizeStr, "min-torrent-size", "", "1MiB",
		"Do not publish torrent which contents size is smaller than (<) this value. -1 == no limit")
	command.Flags().StringVarP(&opts.Sitename, "site", "", "", "Publish site")
	command.Flags().StringVarP(&opts.Clientname, "client", "", "",
		"Local client name. Add torrent to it to start seeding it after published the torrent")
	command.Flags().StringVarP(&opts.ContentPath, "content-path", "", "", "Content path to publish")
	command.Flags().StringVarP(&opts.SavePath, "save-path", "", "", "Save path of contents to publish")
	command.Flags().StringVarP(&opts.Comment, "comment", "", "", `Publish comment. Equivalent to '--meta "comment=..."'`)
	command.Flags().StringVarP(&opts.CommentFile, "comment-file", "", "", `Read comment from file`)
	command.Flags().StringVarP(&opts.MoveOkTo, "move-ok-to", "", "",
		"Move successfully processed content folders to this new save path. Note it applies even in dry run mode")
	command.Flags().StringVarP(&opts.MoveFailTo, "move-fail-to", "", "",
		"Move content folders that failed to publish to this path. It doesn't count content folders that "+
			"do not have a metainfo.nfo file or fail to publish due to network or other temporary problems")
	command.Flags().StringVarP(&opts.MetaArrayKeysStr, "meta-array-keys", "", config.METADATA_ARRAY_KEYS,
		"Array type meta data keys. Comma-separated list. "+
			"Variables of theses names in meta data will be treated and rendered as array. If a such variable in "+
			constants.METADATA_FILE+" is string type, it's will be splitted to array as CSV (comma-separated values)")
	command.Flags().StringArrayVarP(&opts.ImageFiles, "image", "", nil,
		`Extra image (in addition to "cover.*") file names that will also be used in meta of uploaded torrent. `+
			`Filename or filename pattern relative to content path of torrent. E.g. "screenshot-*.png". `+
			`Non-existent file names or names without a valid image extension are ignored`)
	command.Flags().StringArrayVarP(&opts.Fields, "meta", "", nil,
		`Manually set meta values of torrent(s) to publish. Url query string format. E.g. "title=foo&author=bar"`)
	command.Flags().StringArrayVarP(&opts.MapSavePaths, "map-save-path", "", nil,
		`Used with "--use-comment-meta". Map save path from local file system to the file system of BitTorrent client. `+
			`Format: "local_path|client_path". `+constants.HELP_ARG_PATH_MAPPERS)
	command.MarkFlagRequired("site")
	return command
}
