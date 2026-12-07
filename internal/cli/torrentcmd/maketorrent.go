package torrentcmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/influxdata/go-prompt"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/constants"
	torrentutil "github.com/sagan/ptool/internal/torrent"
)

type maketorrentOptions struct {
	session                           *app.Session
	all                               bool
	allowFilenameRestrictedCharacters bool
	comment                           string
	createdBy                         string
	creationDate                      string
	excludes                          []string
	filenameLengthLimit               int64
	force                             bool
	infoName                          string
	output                            string
	pieceLengthStr                    string
	private                           bool
	public                            bool
	trackers                          []string
	urlList                           []string
}

func newMaketorrentCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &maketorrentOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:     "maketorrent {content-path}",
		Aliases: []string{"createtorrent", "mktorrent", "make"},
		Short:   "Make (create) a .torrent (metainfo) file from content folder or file in file system.",
		Long: fmt.Sprintf(`Make (create) a .torrent (metainfo) file from content folder or file in file system.
By default, it saves created torrent to "{content-name}.torrent" file,
where "{content-name}" is is folder or file name of "{content-path}".
To manually set the output .torrent filename, use "--output" flag; set it to "-" to directly output to stdout.
It creates BitTorrent v1 format torrent. V2 or hybrid format is NOT supported at this time.

Examples:
  ptool maketorrent ./MyVideos # output: ./MyVideos.torrent

  # --public : add common open trackers to created torrent
  # --exclude : Prevent *.txt files from being indexed in created torrent
  ptool maketorrent ./MyVideos --public --exclude "*.txt"

By default, certain patterns files inside content-path will be ignored and NOT indexed in created .torrent file:
  %s
If "--all" flag is set, the default exclude-patterns will be disabled and ALL files will in indexed.
It's possible to provide your own customized exclude-pattern(s) using "--exclude" flag.

If "--public" flag is set, ptool will add the following open trackers to created .torrent file:
  %s
To create a private torrent (for uploading to Private Trackers site), set "--private" flag.`,
			strings.Join(constants.DefaultIgnorePatterns, " ; "), strings.Join(constants.OpenTrackers, "\n  ")),
		Args: cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE: c.maketorrent,
	}
	command.Flags().BoolVarP(&c.allowFilenameRestrictedCharacters, "allow-filename-restricted-characters", "", false,
		`Allow making torrent which content filenames contain invalid char in Windows, e.g. '?' char`)
	command.Flags().BoolVarP(&c.all, "all", "a", false, `Index all files of content folder to created torrent. `+
		`If not set, ptool will ignore files with certain patterns names inside content folder: `+
		strings.Join(constants.DefaultIgnorePatterns, " ; "))
	command.Flags().BoolVarP(&c.private, "private", "p", false, `Mark created torrent as private ("info.private" field)`)
	command.Flags().BoolVarP(&c.public, "public", "P", false, `Mark created torrent as public (non-private), `+
		`ptool will automatically add common pre-defined open trackers to it`)
	command.Flags().BoolVarP(&c.force, "force", "", false, "Force overwrite existing output .torrent file in disk")
	command.Flags().Int64VarP(&c.filenameLengthLimit, "filename-length-limit", "",
		constants.TORRENT_CONTENT_FILENAME_LENGTH_LIMIT,
		"By default, ptool refuses to make torrent which contents contain any file which name's length "+
			"(or any segment of it's relative path's length) is longer than (>) these bytes (UTF-8 string). "+
			"Too long name files could cause problems when downloading / "+
			"seeding the torrent. Set to -1 to lift the restriction")
	command.Flags().StringVarP(&c.pieceLengthStr, "piece-length", "", constants.TORRENT_DEFAULT_PIECE_LENGTH,
		`Set the piece length ("info"."piece length" field) of created .torrent`)
	command.Flags().StringVarP(&c.output, "output", "", "", `Set the output .torrent filename. `+
		`Use "-" to output to stdout`)
	command.Flags().StringVarP(&c.infoName, "info-name", "", "", `Manually set the "info.name" field of created torrent`)
	command.Flags().StringVarP(&c.comment, "comment", "", "", `Set the "comment" field of created torrent`)
	command.Flags().StringVarP(&c.createdBy, "created-by", "", "",
		`Manually set the "created by" field of created torrent. To unset this field, set it to "`+constants.NONE+`"`)
	command.Flags().StringVarP(&c.creationDate, "creation-date", "", "",
		`Set the "creation date" field of torrent. E.g. "2024-01-20 15:00:00" (local timezone), `+
			`or a unix timestamp integer (seconds). Default to now; To unset this field, set it to "`+constants.NONE+`"`)
	command.Flags().StringArrayVarP(&c.trackers, "tracker", "", nil,
		`Set the trackers ("Announce" & "AnnounceList" field) of created torrent`)
	command.Flags().StringArrayVarP(&c.excludes, "exclude", "", nil,
		`Specifiy patterns of files that will NOT be included (indexed) to created torrent. `+
			`Use gitignore-style, checked against relative path of the file to the root folder. `+
			`E.g. "*.txt"`)
	command.Flags().StringArrayVarP(&c.urlList, "url-list", "", nil,
		`Set the "url list" field (BEP 19 WebSeeds) of created torrent`)
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex != 1 {
			return nil
		}
		if info.LastArgIsFlag {
			return nil
		}
		return suggest.FileArg(info.MatchingPrefix, "", false)
	})
	return command
}

func (c *maketorrentOptions) maketorrent(cmd *cobra.Command, args []string) (err error) {
	if c.private && c.public {
		return fmt.Errorf("--private and --public flags are NOT compatible")
	}
	contentPath, err := filepath.Abs(args[0])
	if err != nil {
		return fmt.Errorf("failed to get abs path of %q: %w", args[0], err)
	}
	optoins := &torrentutil.TorrentMakeOptions{
		ContentPath:                   contentPath,
		Output:                        c.output,
		Public:                        c.public,
		Private:                       c.private,
		All:                           c.all,
		Force:                         c.force,
		PieceLengthStr:                c.pieceLengthStr,
		Comment:                       c.comment,
		InfoName:                      c.infoName,
		UrlList:                       c.urlList,
		Trackers:                      c.trackers,
		Excludes:                      c.excludes,
		CreatedBy:                     c.createdBy,
		CreationDate:                  c.creationDate,
		AllowRestrictedCharInFilename: c.allowFilenameRestrictedCharacters,
		FilenameLengthLimit:           c.filenameLengthLimit,
	}
	if len(optoins.Trackers) == 0 && !optoins.Public {
		log.Warnf(`Warning: the created .torrent file will NOT have any trackers. ` +
			`Use "--tracker" flag to add a tracker; ` +
			`For public (non-private) torrent, use "--public" to add pre-defined open trackers`)
	}
	tinfo, err := torrentutil.MakeTorrent(optoins)
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "\nSuccessfully created torrent file:\n")
	cli.PrintTorrent(os.Stderr, c.session.Sites, tinfo, c.output, true)
	cli.PrintTorrentFiles(os.Stderr, tinfo, true, false)
	return nil
}
