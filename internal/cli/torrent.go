package cli

import (
	"bytes"
	"fmt"
	"io"
	"strings"
	"text/template"

	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/client"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/site/catalog"
	"github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
)

func PrintTorrent(f io.Writer, sites *site.Manager, meta *torrent.TorrentMeta, name string, showAll bool) {
	trackerUrl := ""
	if len(meta.Trackers) > 0 {
		trackerUrl = meta.Trackers[0]
	}

	sitenameStr := ""
	var err error
	if sitenameStr, err = sites.GuessSiteByTrackers(meta.Trackers, ""); sitenameStr != "" {
		sitenameStr = fmt.Sprintf(" (site: %s)", sitenameStr)
	} else if err != nil {
		log.Warnf("Failed to find match site for %s by trackers: %v", name, err)
	} else if site := catalog.GetPublicSite("", meta.Trackers...); site != nil {
		sitenameStr = fmt.Sprintf(" (site: %s)", site.Name)
	}
	rootFile := "" // root folder or single content file
	if meta.SingleFileTorrent {
		rootFile = meta.Files[0].Path
	} else if meta.RootDir != "" {
		rootFile = meta.RootDir + "/"
	}
	fmt.Fprintf(f, "%s : infohash = %s ; size = %s (%d) ; root = %q ; tracker = %s%s\n", name, meta.InfoHash,
		util.BytesSize(float64(meta.Size)), len(meta.Files), rootFile, trackerUrl, sitenameStr)
	if showAll {
		comments := []string{}
		if meta.MetaInfo.Comment != "" {
			comments = append(comments, meta.MetaInfo.Comment)
		}
		if meta.IsPrivate() {
			comments = append(comments, "private")
		}
		if meta.Info.Source != "" {
			comments = append(comments, fmt.Sprintf("source:%q", meta.Info.Source))
		}
		if meta.MetaInfo.CreatedBy != "" {
			comments = append(comments, fmt.Sprintf("created_by:%q", meta.Info.Source))
		}
		creationDate := "-"
		if meta.MetaInfo.CreationDate > 0 {
			creationDate = fmt.Sprintf("%q (%d)", util.FormatTime(meta.MetaInfo.CreationDate), meta.MetaInfo.CreationDate)
		}
		comment := ""
		if len(comments) > 0 {
			comment = " // " + strings.Join(comments, ", ")
		}
		if meta.SingleFileTorrent {
			fmt.Fprintf(f, "! SingleFile = %q ; ", meta.Files[0].Path)
		} else {
			fmt.Fprintf(f, "! RootDir = %q ; ", meta.RootDir)
		}
		fmt.Fprintf(f, "RawSize = %d ; PieceLength = %s ; PiecesHash = %s ; CreationDate = %s ; AllTrackers (%d): %s ;%s\n",
			meta.Size, util.BytesSizeAround(float64(meta.Info.PieceLength)), meta.PiecesHash,
			creationDate, len(meta.Trackers), strings.Join(meta.Trackers, " | "), comment)
		if !meta.IsPrivate() {
			fmt.Fprintf(f, "! MagnetURI: %s\n", meta.MagnetUrl())
		}
	}
}

func PrintTorrentFiles(f io.Writer, meta *torrent.TorrentMeta, addRootDirPrefix bool, useRawSize bool) {
	fmt.Fprintf(f, "Files:\n")
	for i, file := range meta.Files {
		path := file.Path
		if addRootDirPrefix && meta.RootDir != "" {
			path = meta.RootDir + "/" + path
		}
		if useRawSize {
			fmt.Fprintf(f, "%-5d  %-15d  %s\n", i+1, file.Size, path)
		} else {
			fmt.Fprintf(f, "%-5d  %-10s  %s\n", i+1, util.BytesSize(float64(file.Size)), path)
		}
	}
}

// Get appropriate filename for exported .torrent file. It works similar to [torrent.RenameTorrent] .
// available variables: client, size, infohash, infohash16, category, name, name128.
// The returned name is processed the same way as [RenameTorrent] .
func RenameExportedTorrent(client string, torrent *client.Torrent, renameTemplate *template.Template) (string, error) {
	data := map[string]any{
		"client":     client,
		"size":       util.BytesSize(float64(torrent.Size)),
		"infohash":   torrent.InfoHash,
		"infohash16": torrent.InfoHash[:16],
		"category":   torrent.Category,
		"name":       torrent.Name,
		"name128":    util.StringPrefixInBytes(torrent.Name, 128),
		"torrent":    torrent,
	}
	buf := &bytes.Buffer{}
	err := renameTemplate.Execute(buf, data)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(constants.FilenameRestrictedCharacterReplacer.Replace(buf.String())), nil
}
