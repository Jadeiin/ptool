package clientcmd

import (
	"fmt"
	"os"
	"path"
	"path/filepath"

	"github.com/influxdata/go-prompt"
	"github.com/natefinch/atomic"
	"github.com/shibumi/go-pathspec"
	log "github.com/sirupsen/logrus"
	"github.com/spf13/cobra"
	"golang.org/x/exp/slices"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/client/operations"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/util"
)

type findaloneOptions struct {
	session       *app.Session
	deleteAlone   bool
	force         bool
	mapSavePaths  []string
	moveAloneTo   string
	originalOrder bool
	showAll       bool
	showSum       bool
}

func newFindaloneCommand(session *app.Session, completions *suggest.Suggestions) *cobra.Command {
	c := &findaloneOptions{
		session: session,
	}
	command := &cobra.Command{
		Use:   "findalone {client} {save-path}...",
		Short: "Find alone files (no matched torrent exists in client) in save path(s).",
		Long: `Find alone files (no matched torrent exists in client) in save path(s).
It will read the file list of provided save path(s) in local file system,
find the files that does not belong to any torrent in BitTorrent client.
Only the top-level files of save path(s) will be read, it doesn't scan the dir recursively.

If ptool and the BitTorrent client use different file system (e.g. the client runs in Docker),
then you may want to set the mapper rule of "ptool save path" to "client save path",
which can be done using "--map-save-path" flag. The flag can be set multiple times.

If --all flag is set, it will list all files in save pathes instead of only "alone" files,
and display each file's count of belonged torrents in client.

It prints found "alone" files or dirs to stdout.`,
		Args: cobra.MatchAll(cobra.MinimumNArgs(2), cobra.OnlyValidArgs),
		RunE: c.findalone,
	}
	command.Flags().BoolVarP(&c.showSum, "sum", "", false, "Show summary only")
	command.Flags().BoolVarP(&c.showAll, "all", "a", false,
		"Show the list of all files in save pathes with the count of each file's belonged torrents in client")
	command.Flags().BoolVarP(&c.originalOrder, "original-order", "", false,
		`Used with "--all". Display the list in original (filename asc) order instead of count desc order`)
	command.Flags().BoolVarP(&c.deleteAlone, "delete-alone", "", false, "Delete found alone files")
	command.Flags().BoolVarP(&c.force, "force", "", false, "Force do move / delete action for found alone files")
	command.Flags().StringVarP(&c.moveAloneTo, "move-alone-to", "", "", "Move found alone files to this dir")
	command.Flags().StringArrayVarP(&c.mapSavePaths, "map-save-path", "", nil,
		`Map save path that ptool sees to the one that the BitTorrent client sees. `+
			`Format: "original_save_path|client_save_path". `+constants.HELP_ARG_PATH_MAPPERS)
	completions.Add(command, func(document *prompt.Document) []prompt.Suggest {
		info := suggest.Parse(document)
		if info.LastArgIndex < 1 {
			return nil
		}
		if info.LastArgIsFlag {
			return nil
		}
		if info.LastArgIndex != 1 {
			return nil
		}
		return completions.ClientArg(info.MatchingPrefix)
	})
	return command
}

type File struct {
	Path  string // abs full path
	Count int64  // torrent count
}

func (c *findaloneOptions) findalone(cmd *cobra.Command, args []string) error {
	if !c.showAll && c.originalOrder {
		return fmt.Errorf("--original-order must be used with --all flag")
	}
	if c.showAll && c.showSum {
		return fmt.Errorf("--sum and --all flags are NOT compatible")
	}
	if util.CountNonZeroVariables(c.deleteAlone, c.moveAloneTo) > 1 {
		return fmt.Errorf("--delete-alone and --move-alone-to flags are NOT compatible")
	}
	if c.moveAloneTo != "" && !util.DirExists(c.moveAloneTo) {
		return fmt.Errorf("move-to does NOT exist or is not dir")
	}
	clientName := args[0]
	savePathes := util.Map(args[1:], func(p string) string {
		return path.Clean(util.ToSlash(p))
	})
	clientInstance, err := c.session.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	var savePathMapper *operations.PathMapper
	if len(c.mapSavePaths) > 0 {
		savePathMapper, err = operations.NewPathMapper(c.mapSavePaths)
		if err != nil {
			return fmt.Errorf("invalid map-save-path(s): %w", err)
		}
	}

	contentRootFiles := map[string]int64{}
	torrents, err := clientInstance.GetTorrents("", "", true)
	if err != nil {
		return fmt.Errorf("failed to get client torrents: %w", err)
	}
	for _, torrent := range torrents {
		contentPath := util.ToSlash(torrent.ContentPath)
		if savePathMapper != nil {
			if _contentPath, match := savePathMapper.After2Before(contentPath); !match {
				log.Debugf("Torrent %s (%s) save path %q does not match with any map-save-path rule, ignore it",
					torrent.Name, torrent.InfoHash, contentPath)
				continue
			} else {
				contentPath = _contentPath
			}
		}
		contentRootFiles[contentPath]++
	}

	var files []File
	errorCnt := int64(0)
	cntAlone := int64(0)
	cntNonAlone := int64(0)
	for _, savePath := range savePathes {
		entries, err := os.ReadDir(savePath)
		if err != nil {
			log.Errorf("Failed to read save-path %s: %v", savePath, err)
			errorCnt++
			continue
		}
		for _, entry := range entries {
			if util.First(pathspec.GitIgnore(constants.DefaultIgnorePatterns, entry.Name())) {
				log.Debugf("Skip ignored file %q", entry.Name())
				continue
			}
			fullpath := path.Join(savePath, entry.Name())
			if slices.Contains(savePathes, fullpath) {
				continue
			}
			if contentRootFiles[fullpath] == 0 {
				cntAlone++
			} else {
				cntNonAlone++
			}
			// output in host sep
			files = append(files, File{filepath.Clean(fullpath), contentRootFiles[fullpath]})
		}
	}

	if !c.originalOrder {
		slices.SortStableFunc(files, func(a File, b File) int { return int(b.Count - a.Count) })
	}
	if !c.showSum {
		for _, file := range files {
			if c.showAll {
				fmt.Printf("%-3d  %s\n", file.Count, file.Path)
			} else if file.Count == 0 {
				fmt.Printf("%s\n", file.Path)
			}
		}
	}
	fmt.Printf("Alone files: %d\n", cntAlone)
	fmt.Printf("Non-alone files: %d\n", cntNonAlone)

	if cntAlone > 0 && (c.moveAloneTo != "" || c.deleteAlone) {
		if !c.force {
			var tip string
			if c.deleteAlone {
				tip = fmt.Sprintf("%d alone files will be deleted", cntAlone)
			} else {
				tip = fmt.Sprintf("%d alone files will be moved to %q dir", cntAlone, c.moveAloneTo)
			}
			if !cli.AskYesNoConfirm(tip) {
				return fmt.Errorf("abort")
			}
		}
		if c.deleteAlone {
			fmt.Printf("Deleting alone files\n")
		} else {
			fmt.Printf("Moving alone files\n")
		}
		cntHandled := int64(0)
		for i, file := range files {
			if file.Count > 0 {
				continue
			}
			if !c.showSum {
				fmt.Printf("(%d/%d) ", i+1, len(files))
			}
			if c.deleteAlone {
				err = os.RemoveAll(file.Path)
			} else if targetpath := filepath.Join(c.moveAloneTo, filepath.Base(file.Path)); util.FileExists(targetpath) {
				err = fmt.Errorf("move target %q exists", targetpath)
			} else {
				err = atomic.ReplaceFile(file.Path, targetpath)
			}
			if !c.showSum {
				if err != nil {
					fmt.Printf("X %q: %v\n", file.Path, err)
				} else {
					fmt.Printf("✓ %q\n", file.Path)
					cntHandled++
				}
			}
		}
		fmt.Printf("Success processed files: %d\n", cntHandled)
	}
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
