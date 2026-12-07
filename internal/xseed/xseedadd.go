package xseed

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/util"
)

type AddOptions struct {
	AddCategory string
	AddPaused   bool
	AddTags     string
	Category    string
	Check       bool
	DefaultSite string
	DeleteAdded bool
	DryRun      bool
	Filter      string
	ForceLocal  bool
	RenameAdded bool
	Tag         string
}

func RunAdd(clientName string, torrents []string, stdinTorrentContents []byte, opts AddOptions, env Environment) error {
	clientInstance, err := env.Clients.CreateClient(clientName)
	if err != nil {
		return fmt.Errorf("failed to create client: %w", err)
	}
	clientTorrents, err := clientInstance.GetTorrents("seeding", opts.Category, true)
	if err != nil {
		return fmt.Errorf("failed to get client torrents: %w", err)
	}
	fixedTags := util.SplitCsv(opts.AddTags)
	clientTorrents = util.Filter(clientTorrents, func(t *client.Torrent) bool {
		return t.IsFullComplete() && !t.HasTag(config.NOXSEED_TAG) && (opts.Tag == "" || t.HasAnyTag(opts.Tag))
	})
	sort.Slice(clientTorrents, func(i, j int) bool {
		if clientTorrents[i].Size != clientTorrents[j].Size {
			return clientTorrents[i].Size > clientTorrents[j].Size
		}
		a, b := 0, 0
		if clientTorrents[i].HasTag(config.XSEED_TAG) {
			a = 1
		}
		if clientTorrents[j].HasTag(config.XSEED_TAG) {
			b = 1
		}
		if a != b {
			return a < b
		}
		if clientTorrents[i].Name != clientTorrents[j].Name {
			return clientTorrents[i].Name < clientTorrents[j].Name
		}
		return clientTorrents[i].InfoHash < clientTorrents[j].InfoHash
	})
	errorCnt := int64(0)
	for i, torrent := range torrents {
		fmt.Fprintf(env.Output, "(%d/%d) ", i+1, len(torrents))
		content, tinfo, _, sitename, _, _, isLocal, err :=
			env.Torrents.GetTorrentContent(false, torrent, opts.DefaultSite, opts.ForceLocal, false, stdinTorrentContents, false, nil)
		if err != nil {
			fmt.Fprintf(env.Output, "X%s: failed to get: %v\n", torrent, err)
			errorCnt++
			continue
		}
		if t, _ := clientInstance.GetTorrent(tinfo.InfoHash); t != nil {
			fmt.Fprintf(env.Output, "!%s: already exists in client as %s (%s)\n", torrent, t.InfoHash, t.Name)
			continue
		}
		var matchClientTorrent *client.Torrent
		for _, clientTorrent := range clientTorrents {
			if clientTorrent.Size > tinfo.Size {
				continue
			} else if clientTorrent.Size < tinfo.Size {
				break
			}
			clientTorrentContents, err := clientInstance.GetTorrentContents(clientTorrent.InfoHash)
			if err != nil {
				log.Debugf("failed to get client torrent contents info: %v", err)
				continue
			}
			compareResult := CheckFiles(tinfo, clientTorrentContents)
			if compareResult == 0 {
				log.Debugf("Torrent %s has the same contents with client %s torrent.\n", torrent, clientName)
			} else if compareResult == 1 {
				log.Debugf("Torrent %s has the same (partial) contents with client %s torrent.\n", torrent, clientName)
			} else if compareResult == -2 {
				log.Debugf("Torrent %s has the DIFFERENT root folder, but same contents with client %s torrent.\n",
					torrent, clientName)
			} else {
				log.Debugf("Torrent %s does NOT has the same contents with client %s torrent.\n", torrent, clientName)
			}
			if compareResult >= 0 {
				matchClientTorrent = clientTorrent
				break
			}
		}
		if matchClientTorrent == nil {
			fmt.Fprintf(env.Output, "X%s: no matched target torrent found in client\n", torrent)
			errorCnt++
			continue
		}
		if opts.DryRun {
			fmt.Fprintf(env.Output, "✓%s: matches with client torrent %s (%s) (dry-run)\n",
				torrent, matchClientTorrent.InfoHash, matchClientTorrent.Name)
			continue
		}
		category := matchClientTorrent.Category
		if opts.AddCategory != "" {
			category = opts.AddCategory
		}
		tags := []string{config.XSEED_TAG}
		if sitename != "" {
			tags = append(tags, client.GenerateTorrentTagFromSite(sitename))
		}
		tags = append(tags, fixedTags...)
		ratioLmit := float64(0)
		if tinfo.IsPrivate() {
			tags = append(tags, config.PRIVATE_TAG)
		} else {
			tags = append(tags, config.PUBLIC_TAG)
			ratioLmit = env.Config.Get().PublicTorrentRatioLimit
		}
		err = clientInstance.AddTorrent(context.Background(), content, &client.TorrentOption{
			SavePath:     matchClientTorrent.SavePath,
			Category:     category,
			Tags:         tags,
			Pause:        opts.AddPaused,
			SkipChecking: !opts.Check,
			RatioLimit:   ratioLmit,
		}, nil)
		if err != nil {
			fmt.Fprintf(env.Output, "X%s: matched with client torrent %s (%s), but failed to add to client: %v\n",
				torrent, matchClientTorrent.InfoHash, matchClientTorrent.Name, err)
			errorCnt++
		} else {
			fmt.Fprintf(env.Output, "✓%s: matched with client torrent %s (%s), added to client, save path: %s\n",
				torrent, matchClientTorrent.InfoHash, matchClientTorrent.Name, matchClientTorrent.SavePath)
			if isLocal && torrent != "-" {
				if opts.RenameAdded && !strings.HasSuffix(torrent, constants.FILENAME_SUFFIX_ADDED) {
					if err := os.Rename(torrent, util.TrimAnySuffix(torrent,
						constants.ProcessedFilenameSuffixes...)+constants.FILENAME_SUFFIX_ADDED); err != nil {
						log.Debugf("Failed to rename %s to *%s: %v", torrent, constants.FILENAME_SUFFIX_ADDED, err)
					}
				} else if opts.DeleteAdded {
					if err := os.Remove(torrent); err != nil {
						log.Debugf("Failed to delete %s: %v", torrent, err)
					}
				}
			}
		}
	}
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
