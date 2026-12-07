package torrentcmd

import (
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"strings"

	"github.com/google/shlex"
	"github.com/influxdata/go-prompt"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client/operations"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/torrent/rclone"
	"github.com/sagan/ptool/internal/util"
)

type verifytorrentOptions struct {
	session              *app.Session
	checkHash            bool
	checkMinLengthStr    string
	checkQuick           bool
	contentPath          string
	defaultSite          string
	forceLocal           bool
	mapSavePaths         []string
	rcloneBinary         string
	rcloneFlags          string
	rcloneLsjsonFilename string
	rcloneSavePath       string
	renameFail           bool
	renameOk             bool
	savePath             string
	showAll              bool
	showSum              bool
	useCommentMeta       bool
}

func newVerifytorrentCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &verifytorrentOptions{
		session: session,
	}
	command := &cobra.Command{
		Use: "verifytorrent {torrentFilename | torrentId | torrentUrl}... " +
			"{--save-path dir | --content-path path | --use-comment-meta | --rclone-lsjson-file file | " +
			"--rclone-save-path path} [--check | --check-quick]",
		Aliases: []string{"verify", "verifytorrents"},
		Short:   "Verify .torrent (metainfo) files are consistent with local disk contents.",
		Long: fmt.Sprintf(`Verify .torrent (metainfo) files are consistent with local disk contents.
%s.

Examples:
  ptool verifytorrent file1.torrent file2.torrent --save-path /root/Downloads
  ptool verifytorrent file.torrent --content-path /root/Downloads/TorrentContentFolder
  ptool verifytorrent *.torrent --rclone-save-path remote:Downloads

Exact one (not less or more) of the following flags must be set.
* --save-path dir : the save path ("Downloads" folder) of torrent content(s).
  It can be used with multiple torrent args.
* --content-path path : the torrent contents path, could be a folder or a single file.
  It can only be used with single torrent arg.
* --use-comment-meta : extract save path from torrent's comment field and use it.
  The "ptool export" and some other cmds can use the same flag to write save path to generated torrent files.
* --rclone-lsjson-file : The filename of index contents that "rclone lsjson --recursive <path>" outputs
  ptool treats <path> as the save path of torrent contents and verify torrents against the index contents.
  For more, see https://github.com/rclone/rclone and https://rclone.org/commands/rclone_lsjson/ .
* --rclone-save-path : The rclone "save path". Instead of reading from --rclone-lsjson-file file, 
  ptool will directly execute "rclone lsjson --recursive <rclone-save-path>"
  and use it's output as index contents. E.g. "remote:Downloads".

By default it will only examine file meta infos (file path & size).
If --check flag is set, it will also do the hash checking.`, constants.HELP_TORRENT_ARGS),
		Args: cobra.MatchAll(cobra.MinimumNArgs(1), cobra.OnlyValidArgs),
		RunE: c.verifytorrent,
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
	command.Flags().BoolVarP(&c.showSum, "sum", "", false, "Show torrents summary only")
	command.Flags().BoolVarP(&c.renameOk, "rename-ok", "", false,
		"Rename verification successed .torrent file to *"+constants.FILENAME_SUFFIX_OK+
			" unless it's name already has that suffix")
	command.Flags().BoolVarP(&c.renameFail, "rename-fail", "", false,
		"Rename verification failed .torrent file to *"+constants.FILENAME_SUFFIX_FAIL+
			" unless it's name already has that suffix")
	command.Flags().BoolVarP(&c.useCommentMeta, "use-comment-meta", "", false,
		`Extract save path from "comment" field of .torrent file and verify against it`)
	command.Flags().BoolVarP(&c.checkHash, "check", "", false, "Do hash checking when verifying torrent files")
	command.Flags().BoolVarP(&c.checkQuick, "check-quick", "", false,
		"Do quick hash checking when verifying torrent files, "+
			"only the first and last piece of each file will do hash computing")
	command.Flags().BoolVarP(&c.forceLocal, "force-local", "", false, "Force treat all arg as local torrent filename")
	command.Flags().BoolVarP(&c.showAll, "all", "a", false, "Show all info")
	command.Flags().StringVarP(&c.contentPath, "content-path", "", "",
		"The path of torrent content. Can only be used with single torrent arg")
	command.Flags().StringVarP(&c.defaultSite, "site", "", "", "Set default site of torrent url")
	command.Flags().StringVarP(&c.savePath, "save-path", "", "", `The "Downloads" folder, save path of torrent contents.`)
	command.Flags().StringVarP(&c.rcloneLsjsonFilename, "rclone-lsjson-file", "", "",
		`The "rclone lsjson --recursive <path>" output filename, ptool treats <path> as the save path of torrent contents`)
	command.Flags().StringVarP(&c.rcloneSavePath, "rclone-save-path", "", "",
		`The rclone save path of "Downloads" folder, ptool will execute "rclone lsjson --recursive <rclone-save-path>" `+
			`and read it's output. E.g. "remote:Downloads"`)
	command.Flags().StringVarP(&c.rcloneFlags, "rclone-flags", "", "",
		`Used with "--rclone-save-path", the additional rclone flags. E.g. "--config rclone.conf"`)
	command.Flags().StringVarP(&c.rcloneBinary, "rclone-binary", "", "rclone",
		`Used with "--rclone-save-path", the path of rclone binary`)
	command.Flags().StringVarP(&c.checkMinLengthStr, "check-min-length", "", "0",
		`Used with "--check-quick". If > 0, the min size of each file's head & tail that must be hash checked. `+
			`E.g. "32MiB". Note: at least 1 (one) torrent piece length of each file's head / tail will always be checked`)
	command.Flags().StringArrayVarP(&c.mapSavePaths, "map-save-path", "", nil,
		`Used with "--use-comment-meta". Map save path from torrent comment to the file system of ptool. `+
			`Format: "comment_save_path|ptool_save_path". `+constants.HELP_ARG_PATH_MAPPERS)
	return command
}

func (c *verifytorrentOptions) verifytorrent(cmd *cobra.Command, args []string) error {
	if util.CountNonZeroVariables(c.useCommentMeta, c.savePath, c.contentPath, c.rcloneSavePath, c.rcloneLsjsonFilename) != 1 {
		return fmt.Errorf("exact one (not less or more) of the --use-comment-meta, --save-path, --content-path, " +
			"--rclone-save-path and --rclone-lsjson-file flags must be set")
	}
	if !c.useCommentMeta && len(c.mapSavePaths) > 0 {
		return fmt.Errorf("--map-save-path must be used with --use-comment-meta flag")
	}
	if c.showSum && c.showAll {
		return fmt.Errorf("--sum and --all flags are NOT compatible")
	}
	if c.rcloneSavePath != "" || c.rcloneLsjsonFilename != "" {
		if c.checkHash || c.checkQuick {
			return fmt.Errorf("--rclone-* can NOT be used with --check or --check-quick flags")
		}
	} else {
		if c.checkHash && c.checkQuick {
			return fmt.Errorf("--check and --check-quick flags are NOT compatible")
		}
	}
	checkMinLength, err := util.RAMInBytes(c.checkMinLengthStr)
	if err != nil {
		return fmt.Errorf("invalid check-min-length: %w", err)
	}
	if checkMinLength > 0 && !c.checkQuick {
		return fmt.Errorf("--check-min-length must be used with --check-quick flag")
	}
	torrents, stdinTorrentContents, err := cli.ParseTorrentsFromArgs(c.session.InShell, args)
	if err != nil {
		return err
	}
	if len(torrents) > 1 && c.contentPath != "" {
		return fmt.Errorf("--content-path flag can only be used to verify single torrent")
	}
	errorCnt := int64(0)
	checkMode := int64(0)
	checkModeStr := constants.NONE
	if c.checkQuick {
		checkMode = 1
		checkModeStr = "quick"
	} else if c.checkHash {
		checkMode = 99
		checkModeStr = "full"
	}
	var rcloneSavePathFs fs.ReadDirFS
	if len(torrents) > 0 && (c.rcloneSavePath != "" || c.rcloneLsjsonFilename != "") {
		var rcloneLsjsonContents []byte
		var err error
		if c.rcloneSavePath != "" {
			args := []string{"lsjson", "--recursive"}
			if c.rcloneFlags != "" {
				if flags, err := shlex.Split(c.rcloneFlags); err != nil {
					return fmt.Errorf("failed to parse rclone flags: %w", err)
				} else {
					args = append(args, flags...)
				}
			}
			args = append(args, c.rcloneSavePath)
			fmt.Fprintf(os.Stderr, "Run %s with args %v\n", c.rcloneBinary, args)
			rcloneCmd := exec.Command(c.rcloneBinary, args...)
			rcloneLsjsonContents, err = rcloneCmd.Output()
		} else {
			rcloneLsjsonContents, err = os.ReadFile(c.rcloneLsjsonFilename)
		}
		if err != nil {
			return fmt.Errorf("failed to get rclone lsjson : %w", err)
		}
		rcloneSavePathFs, err = rclone.GetFsFromRcloneLsjsonResult(rcloneLsjsonContents)
		if err != nil {
			return fmt.Errorf("failed to parse rclone lsjson file: %w", err)
		}
	}
	var savePathMapper *operations.PathMapper
	if len(c.mapSavePaths) > 0 {
		savePathMapper, err = operations.NewPathMapper(c.mapSavePaths)
		if err != nil {
			return fmt.Errorf("invalid map-save-path (s): %w", err)
		}
	}

	statistics := operations.NewTorrentsStatistics()
	for i, torrent := range torrents {
		if !c.showSum {
			fmt.Printf("(%d/%d) ", i+1, len(torrents))
		}
		_, tinfo, _, _, _, _, isLocal, err :=
			c.session.Torrents.GetTorrentContent(c.session.InShell, torrent, c.defaultSite, c.forceLocal, false, stdinTorrentContents, false, nil)
		if err != nil {
			if !c.showSum {
				fmt.Printf("X torrent %s: failed to get: %v\n", torrent, err)
			}
			statistics.UpdateTinfo(operations.TORRENT_INVALID, nil)
			errorCnt++
			continue
		}
		if c.showAll {
			cli.PrintTorrent(os.Stdout, c.session.Sites, tinfo, torrent, true)
		}
		if c.useCommentMeta {
			if commentMeta := tinfo.DecodeComment(); commentMeta == nil {
				err = fmt.Errorf("failed to parse comment meta")
			} else if commentMeta.SavePath == "" {
				err = fmt.Errorf("comment meta has empty save_path")
			} else {
				log.Debugf("Found torrent %s comment meta %v", torrent, commentMeta)
				c.savePath = commentMeta.SavePath
				if savePathMapper != nil {
					if _savePath, match := savePathMapper.Before2After(c.savePath); !match {
						err = fmt.Errorf("comment save path %q does not match with any map-save-path rule", c.savePath)
					} else {
						c.savePath = _savePath
					}
				}
			}
			if err != nil {
				if !c.showSum {
					fmt.Printf("✕ %s : %v\n", torrent, err)
				}
				statistics.UpdateTinfo(operations.TORRENT_FAILURE, tinfo)
				errorCnt++
				continue
			}
		}
		if rcloneSavePathFs != nil {
			log.Infof("Verifying %s against rclone lsjson output", torrent)
			err = tinfo.VerifyAgaintSavePathFs(rcloneSavePathFs)
		} else {
			log.Infof("Verifying %s (savepath=%s, contentpath=%s, checkhash=%t)", torrent, c.savePath, c.contentPath, c.checkHash)
			_, err = tinfo.Verify(c.savePath, c.contentPath, checkMode, checkMinLength)
		}
		if err != nil {
			if !c.showSum {
				fmt.Printf("X torrent %s: contents do NOT match with disk content(s) (hash check = %s): %v\n",
					torrent, checkModeStr, err)
			}
			statistics.UpdateTinfo(operations.TORRENT_FAILURE, tinfo)
			errorCnt++
			if isLocal && torrent != "-" && c.renameFail && !strings.HasSuffix(torrent, constants.FILENAME_SUFFIX_FAIL) {
				if err := os.Rename(torrent, util.TrimAnySuffix(torrent,
					constants.ProcessedFilenameSuffixes...)+constants.FILENAME_SUFFIX_FAIL); err != nil {
					log.Debugf("Failed to rename %s to *%s: %v", torrent, constants.FILENAME_SUFFIX_FAIL, err)
				}
			}
		} else {
			statistics.UpdateTinfo(operations.TORRENT_SUCCESS, tinfo)
			if isLocal && torrent != "-" && c.renameOk && !strings.HasSuffix(torrent, constants.FILENAME_SUFFIX_OK) {
				if err := os.Rename(torrent, util.TrimAnySuffix(torrent,
					constants.ProcessedFilenameSuffixes...)+constants.FILENAME_SUFFIX_OK); err != nil {
					log.Debugf("Failed to rename %s to *%s: %v", torrent, constants.FILENAME_SUFFIX_OK, err)
				}
			}
			if !c.showSum {
				fmt.Printf("✓ torrent %s: contents match with disk content(s) (hash check = %s)\n", torrent, checkModeStr)
			}
		}
		if c.showAll {
			fmt.Printf("\n")
		}
	}
	fmt.Printf("\n")
	statistics.Print(os.Stdout)
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
