package brush

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/site"
	torrentutil "github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
)

const dynamicIgnoreFileSize = 100

func RunDynamic(clientInstance client.Client, siteInstance site.Site, sitename, configDir string, dryRun bool, output io.Writer) error {
	ignoreFile, err := os.OpenFile(filepath.Join(configDir,
		fmt.Sprintf("dynamic-seeding-%s.ignore.txt", sitename)),
		os.O_CREATE|os.O_RDWR, constants.PERM)
	if err != nil {
		return fmt.Errorf("failed to open ignore file: %w", err)
	}
	defer ignoreFile.Close()
	var ignores []string
	if contents, err := io.ReadAll(ignoreFile); err != nil {
		return fmt.Errorf("failed to read ignore file: %w", err)
	} else {
		ignores = strings.Split(string(contents), "\n")
	}
	// A workaround for transmission performance boost. tr can get all infos in batch
	if trClient, ok := clientInstance.(client.MetadataRefresher); ok {
		trClient.RefreshMetadata()
	}
	result, err := doDynamicSeeding(clientInstance, siteInstance, ignores)
	if err != nil {
		return err
	}
	result.Print(output)
	if dryRun {
		log.Warnf("Dry-run. Exit")
		return nil
	}
	errorCnt := int64(0)
	// add
	addedSize := int64(0)
	tags := result.AddTorrentsOption.Tags
	for len(result.AddTorrents) > 0 {
		torrent := result.AddTorrents[0].Id
		if torrent == "" {
			torrent = result.AddTorrents[0].DownloadUrl
		}
		if contents, _, _, err := siteInstance.DownloadTorrent(context.Background(), torrent); err != nil {
			log.Errorf("Failed to download site torrent %s", torrent)
			errorCnt++
		} else if tinfo, err := torrentutil.ParseTorrent(contents); err != nil {
			log.Errorf("Failed to download site torrent %s: is not a valid torrent: %v", torrent, err)
			errorCnt++
		} else {
			var _tags []string
			_tags = append(_tags, tags...)
			if tinfo.IsPrivate() {
				_tags = append(_tags, config.PRIVATE_TAG)
			} else {
				_tags = append(_tags, config.PUBLIC_TAG)
			}
			result.AddTorrentsOption.Name = result.AddTorrents[0].Name
			result.AddTorrentsOption.Tags = _tags
			meta := map[string]int64{}
			if result.AddTorrents[0].Id != "" {
				if id := util.ParseInt(result.AddTorrents[0].ID()); id != 0 {
					meta["id"] = id
				}
			}
			if err := clientInstance.AddTorrent(context.Background(), contents, result.AddTorrentsOption, meta); err != nil {
				log.Errorf("Failed to add site torrent %s to client: %v", torrent, err)
				errorCnt++
			} else {
				addedSize += result.AddTorrents[0].Size
			}
		}
		result.AddTorrents = result.AddTorrents[1:]
	}
	// delete
	deleteSize := int64(0)
	var deleteInfoHashes []string
	var deleteIds []string
	log.Infof("Delete torrents:")
	for len(result.DeleteTorrents) > 0 {
		if deleteSize >= addedSize+result.OverflowSpace {
			break
		}
		deleteSize += result.DeleteTorrents[0].Size
		if result.DeleteTorrents[0].Meta["id"] > 0 {
			deleteIds = append(deleteIds, fmt.Sprint(result.DeleteTorrents[0].Meta["id"]))
		}
		deleteInfoHashes = append(deleteInfoHashes, result.DeleteTorrents[0].InfoHash)
		log.Infof("Torrent %s (%s)", result.DeleteTorrents[0].Name, result.DeleteTorrents[0].InfoHash)
		result.DeleteTorrents = result.DeleteTorrents[1:]
	}
	if len(deleteInfoHashes) > 0 {
		err := client.DeleteTorrentsAuto(clientInstance, deleteInfoHashes)
		log.Infof("Delete torrents result: %v", err)
		if err != nil {
			errorCnt++
		} else if len(deleteIds) > 0 {
			ignores = append(ignores, deleteIds...)
			if len(ignores) > dynamicIgnoreFileSize {
				ignores = ignores[len(ignores)-dynamicIgnoreFileSize:]
			}
			ignoreFile.Truncate(0)
			ignoreFile.Seek(0, 0)
			ignoreFile.WriteString(strings.Join(ignores, "\n"))
		}
	}
	if errorCnt > 0 {
		return fmt.Errorf("%d errors", errorCnt)
	}
	return nil
}
