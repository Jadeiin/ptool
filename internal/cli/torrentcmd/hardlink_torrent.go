package torrentcmd

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/KarpelesLab/reflink"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/constants"
	torrentutil "github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
)

type hardlinkTorrentOptions struct {
	contentPath  string
	force        bool
	linkSavePath string
	setReadonly  bool
	showJson     bool
	sizeLimitStr string
	useReflink   bool
}

func newHardlinkTorrentCommand(completions *suggest.Suggestions) *cobra.Command {
	c := &hardlinkTorrentOptions{}
	command := &cobra.Command{
		Use:   "torrent {file.torrent} --content-path {contentPath} [--link-save-path {savePath}]",
		Short: "Create hardlinked xseedable folder for a torrent from existing contents on disk.",
		Long: `Create hardlinked xseedable folder for a torrent from existing contents on disk.

It tries to locate all content files of {file.torrent} arg from "contentPath" disk folder,
even if existing files in disk have totally different dir structures and / or file names.

Note: the result is NOT guaranteed to be correct, there may be false positives / negatives.

By default, it only displays loating result.
If "--link-save-path string" flag is set, it generated hardlinks of located torrent contents
at the specified save path location.

E.g.
  ptool hardlink torrent MyTorrent.torrent --content-path ./MyTorrentContents
  ptool hardlink torrent MyTorrent.torrent --content-path ./MyTorrentContents --link-save-path ./Downloads
`,
		Args: cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		RunE: c.hardlinkcp,
	}
	completions.Add(command, hardlinkPathSuggestions)
	command.Flags().BoolVarP(&c.force, "force", "", false, `Used with "--link-save-path" flag. `+
		`Generate hardlinks even if only partial torrent files are successfully located in disk`)
	command.Flags().BoolVarP(&c.setReadonly, "set-readonly", "", false, `Set created hardlinks to read-only. `+
		`It doesn't get applied if copy or reflink is used instead of hardlink`)
	command.Flags().BoolVarP(&c.useReflink, "use-reflink", "", false, constants.HELP_ARG_USE_REF_LINK)
	command.Flags().BoolVarP(&c.showJson, "json", "", false, "Show output in json format")
	command.Flags().StringVarP(&c.contentPath, "content-path", "", "",
		`The existing torrent content path (root folder or single file name)`)
	command.Flags().StringVarP(&c.linkSavePath, "link-save-path", "", "",
		`Generate hardlinks of matched torrent content at this save path location`)
	command.Flags().StringVarP(&c.sizeLimitStr, "hardlink-min-size", "", "1MiB",
		"File with size smaller than (<) this value will be copied instead of hardlinked. -1 == always hardlink")
	command.MarkFlagRequired("content-path")
	return command
}

func (c *hardlinkTorrentOptions) hardlinkcp(cmd *cobra.Command, args []string) error {
	if c.force && c.linkSavePath == "" {
		return fmt.Errorf(`"force" must be used with "link-save-path" flag`)
	}
	sizeLimit, _ := util.RAMInBytes(c.sizeLimitStr)
	torrents := util.ParseFilenameArgs(args[0])
	if len(torrents) != 1 {
		return fmt.Errorf("exact 1 (one) torrent arg should be provided")
	}
	torrent := torrents[0]
	torrentContents, err := os.ReadFile(torrent)
	if err != nil {
		return err
	}
	tinfo, err := torrentutil.ParseTorrent(torrentContents)
	if err != nil {
		return err
	}
	result := torrentutil.Locate(tinfo, c.contentPath)
	if c.showJson {
		util.PrintJson(os.Stdout, result)
	} else {
		result.Print(os.Stdout)
	}
	if !result.Ok && !c.force {
		return fmt.Errorf(`failed to locate (all) torrent files in disk`)
	}
	if c.linkSavePath == "" {
		return nil
	}
	if !util.FileExists(c.linkSavePath) {
		return fmt.Errorf(`"link-save-path" %q does not exist`, c.linkSavePath)
	}
	targetRootPath := filepath.Join(c.linkSavePath, tinfo.RootDir)
	if util.FileExists(targetRootPath) {
		if !util.IsEmptyDir(targetRootPath) {
			return fmt.Errorf("link target root %q already exists and is not an empty dir", targetRootPath)
		}
	} else if err := os.MkdirAll(targetRootPath, constants.PERM_DIR); err != nil {
		return fmt.Errorf("failed to create link target root dir: %w", err)
	}

	successCnt := int64(0)
	errCnt := int64(0)
	log.Warnf("Linking...")
	for _, fileLink := range result.TorrentFileLinks {
		if fileLink.State != torrentutil.LocateStateLocated {
			continue
		}
		src := fileLink.FsFiles[fileLink.LinkedFsFileIndex].Path
		dst := filepath.Join(targetRootPath, fileLink.TorrentFile.Path)
		log.Debugf("Link %q => %q", src, dst)
		dir := filepath.Dir(dst)
		var err error
		if err = os.MkdirAll(dir, constants.PERM_DIR); err == nil {
			var srcStat fs.FileInfo
			srcStat, err = os.Stat(src)
			if err == nil {
				if c.useReflink {
					err = reflink.Always(src, dst)
				} else if sizeLimit >= 0 && srcStat.Size() < sizeLimit {
					err = util.CopyFile(src, dst)
				} else {
					err = os.Link(src, dst)
					if c.setReadonly {
						if err := os.Chmod(dst, constants.PERM_RO); err != nil {
							log.Warnf("Failed to set read-only on %q: %v", dst, err)
						}
					}
				}
			}
		}
		if err == nil {
			successCnt++
		} else {
			log.Errorf("Failed to link %q => %q: %v", src, dst, err)
			errCnt++
		}
	}
	if successCnt > 0 {
		log.Warnf("Linked torrent contents to %q. Linked/All files: %d/%d",
			targetRootPath, successCnt, len(result.TorrentFileLinks))
	}
	if errCnt > 0 {
		return fmt.Errorf("%d errors", errCnt)
	}
	return nil
}
