package torrentcmd

import (
	"bytes"
	"fmt"
	"os"
	"strings"
	"text/template"

	"github.com/influxdata/go-prompt"
	"github.com/natefinch/atomic"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/constants"
	torrentutil "github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/util/templates"
)

type edittorrentOptions struct {
	session                          *app.Session
	addPublicTrackers                bool
	addTracker                       string
	doBackup                         bool
	force                            bool
	output                           string
	removeTracker                    string
	replaceCommentMetaSavePathPrefix string
	setPrivate                       bool
	setPublic                        bool
	updateComment                    string
	updateCreatedBy                  string
	updateCreationDate               string
	updateInfoName                   string
	updateInfoSource                 string
	updateTracker                    string
	useCommentMeta                   bool
}

func newEdittorrentCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &edittorrentOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:     "edittorrent {torrentFilename}...",
		Aliases: []string{"edit", "edittorrents"},
		Short:   "Edit .torrent (metainfo) files.",
		Long: fmt.Sprintf(`Edit .torrent (metainfo) files.
%s

Note: this command is NOT about modifying torrents in BitTorrent client.
To do that, use "modifytorrent" command instead.

By default, it updates local disk .torrent files in place, unless "--output string" flag is set,
in which case the updated .torrent contents will be output to the render result of "output" flag,
which is a Go template that supports the following variables:
* size : Torrent contents size string (e.g. "42GiB")
* id :  Torrent id in site
* site : Torrent site name
* filename : Original torrent filename without ".torrent" extension
* filename128 : The prefix of filename which is at max 128 bytes
* name : Torrent name
* name128 : The prefix of torrent name which is at max 128 bytes
* torrentInfo : The parsed "TorrentMeta" struct of torrent. See help of "parsetorrent" cmd
The torrentInfo variable refers to the new torrent info, after all updatings applied.
E.g. '--output "{{.filename}}.mod.torrent"'
If any arg is a remote (non-local) torrent, "--output" flag must be provided.

It will ask for confirm before updateing torrent files, unless --force flag is set.

Available "editing" flags (at least one of them must be set):
* --remove-tracker
* --add-tracker
* --add-public-trackers
* --update-tracker
* --update-created-by
* --update-creation-date
* --update-info-source
* --update-info-name
* --update-comment
* --set-private
* --set-public
* --replace-comment-meta-save-path-prefix (requires "--use-comment-meta")

If --use-comment-meta flag is set, ptool will parse the "comment" field of torrent
as meta info object in json '{tags, category, save_path, comment}' format,
and allow updating of the properties of the json object.
The "ptool export" and some other cmds have the same flag that would generate .torrent files
with meta info encoded in "comment" field in the above way.

The --use-comment-meta flag relative "editing" flags:
* --replace-comment-meta-save-path-prefix : Update "save_path", replace one prefix with another one.

If --backup flag is set, it will create a backup of original local torrent file before updating it.`,
			constants.HELP_TORRENT_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.edittorrent,
	}
	command.Flags().BoolVarP(&c.force, "force", "", false, "Do update torrent files without confirm")
	command.Flags().BoolVarP(&c.setPrivate, "set-private", "", false,
		`Set "info.private" field to 1 to mark torrent as private. Warning: info-hash of torrents will change`)
	command.Flags().BoolVarP(&c.setPublic, "set-public", "", false,
		`Unset "info.private" field to mark torrent as public (non-private). Warning: info-hash of torrents will change`)
	command.Flags().BoolVarP(&c.addPublicTrackers, "add-public-trackers", "", false,
		`Add common pre-defined open trackers to public (non-private) torrents. If a torrent is private, do nothing`)
	command.Flags().BoolVarP(&c.doBackup, "backup", "", false,
		"Backup original .torrent file to *"+constants.FILENAME_SUFFIX_BACKUP+
			" unless it's name already has that suffix. If the same name backup file already exists, it will be overwrited")
	command.Flags().BoolVarP(&c.useCommentMeta, "use-comment-meta", "", false,
		`Allow editing torrent save path and other infos that is encoded (as json) in "comment" field of torrents`)
	command.Flags().StringVarP(&c.removeTracker, "remove-tracker", "", "",
		"Remove tracker from torrents. If the tracker does NOT exists in the torrent, do nothing")
	command.Flags().StringVarP(&c.addTracker, "add-tracker", "", "",
		"Add new tracker to torrents. If the tracker already exists in the torrent, do nothing")
	command.Flags().StringVarP(&c.updateTracker, "update-tracker", "", "",
		"Set the tracker of torrents. It will become the sole tracker of torrents, all existing ones will be removed")
	command.Flags().StringVarP(&c.updateCreatedBy, "update-created-by", "", "",
		`Update "created by" field of torrents. To unset this field, set it to "`+constants.NONE+`"`)
	command.Flags().StringVarP(&c.updateCreationDate, "update-creation-date", "", "",
		`Update "creation date" field of torrents. E.g. "2024-01-20 15:00:00" (local timezone), `+
			`or a unix timestamp integer (seconds). To unset this field, set it to "`+constants.NONE+`"`)
	command.Flags().StringVarP(&c.updateInfoSource, "update-info-source", "", "",
		`Update "info.source" field of torrents. To unset this field, set it to "`+constants.NONE+
			`". Warning: info-hash of torrents will change`)
	command.Flags().StringVarP(&c.updateInfoName, "update-info-name", "", "",
		`Update "info.name" field of torrents. Warning: info-hash of torrents will change`)
	command.Flags().StringVarP(&c.updateComment, "update-comment", "", "", `Update "comment" field of torrents`)
	command.Flags().StringVarP(&c.replaceCommentMetaSavePathPrefix, "replace-comment-meta-save-path-prefix", "", "",
		`Used with "--use-comment-meta". Update the prefix of 'save_path' property encoded in "comment" field `+
			`of torrents, replace old prefix with new one. Format: "old_path|new_path". E.g. `+
			`"/root/Downloads:/var/Downloads" will change ""/root/Downloads" or "/root/Downloads/..." save path to `+
			`"/var/Downloads" or "/var/Downloads/..."`)
	command.Flags().StringVarP(&c.output, "output", "", "", `Save updated .torrent file contents to these file(s), `+
		`instead of updating the original local files in place. `+constants.HELP_ARG_TEMPLATE+
		`. Available variable placeholders: {{.filename}} and more. Set to "-" to output to stdout`)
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
	return command
}

func (c *edittorrentOptions) edittorrent(cmd *cobra.Command, args []string) error {
	torrents, _, err := cli.ParseTorrentsFromArgs(c.session.InShell, args)
	if err != nil {
		return err
	}
	if len(torrents) == 0 {
		log.Infof("No torrents found")
		return nil
	}
	if len(torrents) == 1 && torrents[0] == "-" {
		return fmt.Errorf(`"-" as reading .torrent content from stdin is NOT supported here`)
	}
	if util.CountNonZeroVariables(c.output, c.doBackup) > 1 {
		return fmt.Errorf("--output and --backup flags are NOT compatible")
	}
	if util.CountNonZeroVariables(c.setPrivate, c.setPublic) > 1 {
		return fmt.Errorf("--set-private and --set-public flags are NOT compatible")
	}
	var outputTemplate *template.Template
	if c.output != "" {
		if c.output == "-" {
			if len(torrents) > 1 {
				return fmt.Errorf("stdout output can only be used with 1 (one) torrent arg")
			}
			if term.IsTerminal(int(os.Stdout.Fd())) {
				return fmt.Errorf(constants.HELP_TIP_TTY_BINARY_OUTPUT)
			}
		} else if outputTemplate, err = templates.GetTemplate(c.output); err != nil {
			return fmt.Errorf("invalid output template: %v", err)
		}
	}
	if util.CountNonZeroVariables(c.removeTracker, c.addTracker, c.addPublicTrackers, c.updateTracker,
		c.updateCreatedBy, c.setPrivate, c.setPublic, c.updateCreationDate, c.updateInfoSource, c.updateInfoName,
		c.updateComment, c.replaceCommentMetaSavePathPrefix) == 0 {
		return fmt.Errorf(`at least one of "--add/remove/update/set/replace-*" flags must be set`)
	}
	if c.updateTracker != "" && (util.CountNonZeroVariables(c.removeTracker, c.addTracker, c.addPublicTrackers) > 0) {
		return fmt.Errorf(`"--update-tracker" flag is NOT compatible with other tracker editing flags`)
	}
	if !c.useCommentMeta && (util.CountNonZeroVariables(c.replaceCommentMetaSavePathPrefix) > 0) {
		return fmt.Errorf(`editing of comment meta fields must be used with "--use-comment-meta" flag`)
	}
	var savePathReplaces []string
	if c.replaceCommentMetaSavePathPrefix != "" {
		savePathReplaces = strings.Split(c.replaceCommentMetaSavePathPrefix, ":")
		if len(savePathReplaces) != 2 || savePathReplaces[0] == "" {
			return fmt.Errorf("invalid --replace-comment-meta-save-path-prefix")
		}
	}
	infoSource := c.updateInfoSource
	if infoSource == constants.NONE {
		infoSource = ""
	}
	createdBy := c.updateCreatedBy
	if createdBy == constants.NONE {
		createdBy = ""
	}
	creationDate := int64(0)
	if c.updateCreationDate != "" {
		if c.updateCreationDate == constants.NONE {
			creationDate = 0
		} else {
			ts, err := util.ParseTime(c.updateCreationDate, nil)
			if err != nil {
				return fmt.Errorf("invalid update-creation-date: %w", err)
			}
			creationDate = ts
		}
	}
	errorCnt := int64(0)
	cntTorrents := int64(0)

	if !c.force {
		fmt.Fprintf(os.Stderr, "Will edit (update) the following .torrent files:")
		for _, torrent := range torrents {
			fmt.Fprintf(os.Stderr, "  %q", torrent)
		}
		fmt.Fprintf(os.Stderr, "\n\nApplying the below modifications:\n-----\n")
		if c.removeTracker != "" {
			fmt.Fprintf(os.Stderr, "Remove tracker: %q\n", c.removeTracker)
		}
		if c.addTracker != "" {
			fmt.Fprintf(os.Stderr, "Add tracker: %q\n", c.addTracker)
		}
		if c.addPublicTrackers {
			fmt.Fprintf(os.Stderr, "Add public trackers:\n  %s\n", strings.Join(constants.OpenTrackers, "\n  "))
		}
		if c.updateTracker != "" {
			fmt.Fprintf(os.Stderr, "Update tracker: %q\n", c.updateTracker)
		}
		if c.updateCreatedBy != "" {
			fmt.Fprintf(os.Stderr, `Update "created_by" field: %q`+"\n", c.updateCreatedBy)
		}
		if c.updateCreationDate != "" {
			fmt.Fprintf(os.Stderr, `Update "creation_date" field: %q`+"\n", c.updateCreationDate)
		}
		if c.updateInfoSource != "" {
			fmt.Fprintf(os.Stderr, `Update "info.source" field: %q`+"\n", c.updateInfoSource)
		}
		if c.updateInfoName != "" {
			fmt.Fprintf(os.Stderr, `Update "info.name" field: %q`+"\n", c.updateInfoName)
		}
		if c.updateComment != "" {
			fmt.Fprintf(os.Stderr, `Update "comment" field: %q`+"\n", c.updateComment)
		}
		if c.setPrivate {
			fmt.Fprintf(os.Stderr, `Set "info.private" field = 1`+"\n")
		} else if c.setPublic {
			fmt.Fprintf(os.Stderr, `Unset "info.private" field`+"\n")
		}
		if c.replaceCommentMetaSavePathPrefix != "" {
			fmt.Fprintf(os.Stderr, `Replace prefix of 'save_path' meta in "comment" field: %q => %q`+"\n",
				savePathReplaces[0], savePathReplaces[1])
		}
		fmt.Fprintf(os.Stderr, "-----\n\n")
		if c.updateInfoSource != "" || c.updateInfoName != "" || c.setPrivate || c.setPublic {
			fmt.Fprintf(os.Stderr, "Warning: the info-hash of torrents will change.\n")
		}
		if c.output != "" && c.output != "-" && util.FileExists(c.output) {
			fmt.Fprintf(os.Stderr, "Warning: output %q already exists and will be overwritten.\n", c.output)
		}
		if c.output != "" {
			fmt.Fprintf(os.Stderr, "Updated torrent will be output to: %s\n", c.output)
		}
		if !cli.AskYesNoConfirm("Will update torrent files") {
			return fmt.Errorf("abort")
		}
	}

	for i, torrent := range torrents {
		fmt.Fprintf(os.Stderr, "(%d/%d) ", i+1, len(torrents))
		_, tinfo, _, sitename, filename, id, isLocal, err :=
			c.session.Torrents.GetTorrentContent(c.session.InShell, torrent, "", false, false, nil, false, nil)
		if err != nil {
			log.Errorf("Failed to parse %s: %v", torrent, err)
			errorCnt++
			continue
		}
		var commentMeta *torrentutil.TorrentCommentMeta
		if c.useCommentMeta {
			commentMeta = tinfo.DecodeComment()
		}
		changed := false
		if c.removeTracker != "" {
			err = tinfo.RemoveTracker(c.removeTracker)
			switch err {
			case torrentutil.ErrNoChange:
				err = nil
			case nil:
				changed = true
			}
		}
		if err == nil && c.addTracker != "" {
			err = tinfo.AddTracker(c.addTracker, -1)
			switch err {
			case torrentutil.ErrNoChange:
				err = nil
			case nil:
				changed = true
			}
		}
		if err == nil && c.addPublicTrackers && !tinfo.IsPrivate() {
			for _, tracker := range constants.OpenTrackers {
				if tinfo.AddTracker(tracker, -1) == nil {
					changed = true
				}
			}
		}
		if err == nil && c.updateTracker != "" {
			err = tinfo.UpdateTracker(c.updateTracker)
			switch err {
			case torrentutil.ErrNoChange:
				err = nil
			case nil:
				changed = true
			}
		}
		if err == nil && c.updateCreatedBy != "" {
			err = tinfo.UpdateCreatedBy(createdBy)
			switch err {
			case torrentutil.ErrNoChange:
				err = nil
			case nil:
				changed = true
			}
		}
		if err == nil && c.updateCreationDate != "" {
			err = tinfo.UpdateCreationDate(creationDate)
			switch err {
			case torrentutil.ErrNoChange:
				err = nil
			case nil:
				changed = true
			}
		}
		if err == nil && c.updateInfoSource != "" {
			err = tinfo.UpdateInfoSource(infoSource)
			switch err {
			case torrentutil.ErrNoChange:
				err = nil
			case nil:
				changed = true
			}
		}
		if err == nil && c.updateInfoName != "" {
			err = tinfo.UpdateInfoName(c.updateInfoName)
			switch err {
			case torrentutil.ErrNoChange:
				err = nil
			case nil:
				changed = true
			}
		}
		if err == nil && (c.setPrivate || c.setPublic) {
			isPrivate := true
			if c.setPublic {
				isPrivate = false
			}
			err = tinfo.SetInfoPrivate(isPrivate)
			switch err {
			case torrentutil.ErrNoChange:
				err = nil
			case nil:
				changed = true
			}
		}
		if err == nil && c.updateComment != "" {
			if c.useCommentMeta {
				if commentMeta == nil {
					commentMeta = &torrentutil.TorrentCommentMeta{}
				}
				if commentMeta.Comment != c.updateComment {
					commentMeta.Comment = c.updateComment
					changed = true
				}
			} else {
				err = tinfo.UpdateComment(c.updateComment)
				switch err {
				case torrentutil.ErrNoChange:
					err = nil
				case nil:
					changed = true
				}
			}
		}
		if err == nil && c.replaceCommentMetaSavePathPrefix != "" && commentMeta != nil {
			if commentMeta.SavePath == savePathReplaces[0] ||
				strings.HasPrefix(commentMeta.SavePath, savePathReplaces[0]+"/") ||
				strings.HasPrefix(commentMeta.SavePath, savePathReplaces[0]+`\`) {
				commentMeta.SavePath = savePathReplaces[1] + commentMeta.SavePath[len(savePathReplaces[0]):]
				changed = true
			}
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "✕ %s : failed to update torrent: %v\n", torrent, err)
			errorCnt++
			continue
		}
		if !changed {
			fmt.Fprintf(os.Stderr, "- %s : no change\n", torrent)
			if c.output == "" {
				continue
			}
		}
		if commentMeta != nil {
			if err = tinfo.EncodeComment(commentMeta); err != nil {
				fmt.Fprintf(os.Stderr, "✕ %s : failed to encode comment meta: %v\n", torrent, err)
				errorCnt++
				continue
			}
		}
		if isLocal && c.doBackup && !strings.HasSuffix(torrent, constants.FILENAME_SUFFIX_BACKUP) {
			if err := util.CopyFile(torrent, util.TrimAnySuffix(torrent,
				constants.ProcessedFilenameSuffixes...)+constants.FILENAME_SUFFIX_BACKUP); err != nil {
				fmt.Fprintf(os.Stderr, "✕ %s : abort updating file due to failed to create backup file: %v\n", torrent, err)
				errorCnt++
				continue
			}
		}
		var data []byte
		if data, err = tinfo.ToBytes(); err != nil {
			fmt.Fprintf(os.Stderr, "✕ %s : failed to generate new contents: %v\n", torrent, err)
			errorCnt++
		} else {
			outputName := ""
			if c.output != "" {
				if c.output == "-" {
					outputName = "-"
					_, err = os.Stdout.Write(data)
				} else {
					outputName, err = torrentutil.RenameTorrent(outputTemplate, sitename, id, filename, tinfo, true)
					if err == nil {
						if outputName != "" {
							err = atomic.WriteFile(outputName, bytes.NewReader(data))
						} else {
							err = fmt.Errorf("output render result is empty")
						}
					}
				}
			} else {
				if isLocal {
					err = atomic.WriteFile(torrent, bytes.NewReader(data))
				} else {
					err = fmt.Errorf(`remote torrent must be used with "--output" flag to specify the save name`)
				}
			}
			if err != nil {
				fmt.Fprintf(os.Stderr, "✕ %s : failed to write new contents: %v\n", torrent, err)
				errorCnt++
			} else {
				if outputName != "" {
					fmt.Fprintf(os.Stderr, "✓ %s : successfully editted and outputted to %s\n", torrent, outputName)
				} else {
					fmt.Fprintf(os.Stderr, "✓ %s : successfully updated\n", torrent)
				}
				cntTorrents++
			}
		}
	}
	fmt.Fprintf(os.Stderr, "\n")
	fmt.Fprintf(os.Stderr, "// Updated torrents: %d\n", cntTorrents)
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
