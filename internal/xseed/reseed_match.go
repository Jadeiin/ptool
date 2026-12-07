package xseed

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/natefinch/atomic"
	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	torrentutil "github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
	"github.com/sagan/ptool/internal/xseed/reseed"
)

type ReseedOptions struct {
	All                bool
	DoDownload         bool
	DownloadDir        string
	MaxConsecutiveFail int64
	ShowJson           bool
	ShowRaw            bool
	SlowMode           bool
	Timeout            int64
	UseCommentMeta     bool
}

func RunReseed(args []string, opts ReseedOptions, env Environment) error {
	savePathes := args
	if env.Config.Get().ReseedUsername == "" || env.Config.Get().ReseedPassword == "" {
		return fmt.Errorf("you must config reseedUsername & reseedPassword in ptool.toml to use reseed functions")
	}
	if util.CountNonZeroVariables(opts.ShowJson, opts.ShowRaw, opts.DoDownload) > 1 {
		return fmt.Errorf("--json & --raw & --download flags are NOT compatible")
	}
	if opts.Timeout <= 0 {
		return fmt.Errorf("timeout must be > 0")
	}
	if opts.DownloadDir == "" {
		opts.DownloadDir = filepath.Join(env.Config.Dir(), "reseed")
	}
	if opts.DoDownload {
		if err := os.MkdirAll(opts.DownloadDir, constants.PERM_DIR); err != nil {
			return fmt.Errorf("failed to create download-dir %s: %w", opts.DownloadDir, err)
		}
	}
	results, results2, err := reseed.GetReseedTorrents(env.HTTP, env.Config.Get().ReseedUsername, env.Config.Get().ReseedPassword,
		env.Config.Get().Sites, env.Sites, opts.Timeout, savePathes...)
	if err != nil {
		return fmt.Errorf("failed to get xseed torrents from reseed server: %w", err)
	}
	var torrents []*reseed.Torrent
	torrents = append(torrents, results...)
	if opts.All {
		torrents = append(torrents, results2...)
	}
	if opts.ShowJson {
		return util.PrintJson(env.Output, torrents)
	} else if opts.ShowRaw {
		fmt.Fprintln(env.Output, strings.Join(util.Map(torrents, func(t *reseed.Torrent) string { return t.ReseedId }), "  "))
		return nil
	} else if !opts.DoDownload {
		if opts.All {
			fmt.Fprintf(env.Errors, "// All xseed (include partial match (warning)) torrents found by Reseed API\n")
		} else {
			fmt.Fprintf(env.Errors, "// Full match (success) xseed torrents found by Reseed API\n")
		}
		fmt.Fprintln(env.Output, strings.Join(util.MapString(torrents), "  "))
		fmt.Fprintf(env.Errors, "// To download these torrents to local, run this command with --download flag,\n")
		return nil
	}

	cntAll := len(torrents)
	cntSuccess := int64(0)
	cntSkip := int64(0)
	errorCnt := int64(0)
	siteConsecutiveFails := map[string]int64{}
	for i, torrent := range torrents {
		if torrent.Id == "" {
			log.Debugf("! ignore reseed torrent %s which site does NOT exists in local", torrent.ReseedId)
			cntSkip++
			continue
		}
		filename := torrent.Id + ".torrent"
		if util.FileExistsWithOptionalSuffix(filepath.Join(opts.DownloadDir, filename), constants.ProcessedFilenameSuffixes...) {
			log.Debugf("! %s (%d/%d): already exists in %s , skip it.\n", torrent, i+1, cntAll, opts.DownloadDir)
			cntSkip++
			continue
		}
		sitename, _, found := strings.Cut(torrent.Id, ".")
		if found && sitename != "" && opts.MaxConsecutiveFail >= 0 && siteConsecutiveFails[sitename] > opts.MaxConsecutiveFail {
			log.Debugf("Skip site %s torrent %s as this site has failed too much times", sitename, torrent.Id)
			cntSkip++
			continue
		}
		if i > 0 && opts.SlowMode {
			util.Sleep(3)
		}
		content, tinfo, _, sitename, _, _, _, err := env.Torrents.GetTorrentContent(false, torrent.Id, "", false, true, nil, true, nil)
		if err != nil {
			fmt.Fprintf(env.Output, "✕ download %s (%d/%d): %v\n", torrent, i+1, cntAll, err)
			errorCnt++
			if sitename != "" {
				if !strings.Contains(err.Error(), "status=404") {
					siteConsecutiveFails[sitename]++
					if opts.MaxConsecutiveFail >= 0 && siteConsecutiveFails[sitename] == opts.MaxConsecutiveFail {
						log.Errorf("Site %s has consecutively failed (to download torrent) too many times, skip it from now",
							sitename)
					}
				} else {
					siteConsecutiveFails[sitename] = 0
				}
			}
			continue
		}
		if sitename != "" {
			siteConsecutiveFails[sitename] = 0
		}
		if opts.UseCommentMeta {
			var useCommentErr error
			var tags []string
			tags = append(tags, config.XSEED_TAG)
			if sitename != "" {
				tags = append(tags, client.GenerateTorrentTagFromSite(sitename))
			}
			if err := tinfo.EncodeComment(&torrentutil.TorrentCommentMeta{
				Tags:     tags,
				SavePath: torrent.SavePath,
			}); err != nil {
				useCommentErr = fmt.Errorf("failed to encode: %w", err)
			} else if data, err := tinfo.ToBytes(); err != nil {
				useCommentErr = fmt.Errorf("failed to re-generate torrent: %w", err)
			} else {
				content = data
			}
			if useCommentErr != nil {
				fmt.Fprintf(env.Output, "✕ %s (%d/%d): failed to update comment: %v\n", torrent, i+1, cntAll, err)
				errorCnt++
				continue
			}
		}
		err = atomic.WriteFile(filepath.Join(opts.DownloadDir, filename), bytes.NewReader(content))
		if err != nil {
			fmt.Fprintf(env.Output, "✕ %s (%d/%d): failed to save to %s : %v\n", torrent, i+1, cntAll, opts.DownloadDir, err)
			errorCnt++
		} else {
			cntSuccess++
			fmt.Fprintf(env.Output, "✓ %s (%d/%d): saved to %s\n", torrent, i+1, cntAll, opts.DownloadDir)
		}
	}
	fmt.Fprintf(env.Output, "\n")
	if cntSuccess > 0 || cntSkip > 0 {
		fmt.Fprintf(env.Output, `Saved %d xseed torrents to %s
Error torrents (failed to download): %d
Skipped torrents (ptool site does NOT exist, already downloaded before, or site failed too many): %d

To add downloaded torrents to local client as xseed torrents, run following command:
  ptool xseedadd <local-client> "%s/*.torrent"
`, cntSuccess, opts.DownloadDir, errorCnt, cntSkip, opts.DownloadDir)
	}
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
