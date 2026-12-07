package source

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"sync"
	"time"

	"github.com/Noooste/azuretls-client"
	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/httpx"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/site/catalog"
	torrentutil "github.com/sagan/ptool/internal/torrent"
	"github.com/sagan/ptool/internal/util"
)

type Reader struct {
	config       *config.Store
	sites        *site.Manager
	mu           sync.Mutex
	lastDownload map[string]time.Time
}

func NewReader(store *config.Store, sites *site.Manager) *Reader {
	return &Reader{config: store, sites: sites, lastDownload: make(map[string]time.Time)}
}

func (r *Reader) downloadWait(name string, interval time.Duration) {
	r.mu.Lock()
	last := r.lastDownload[name]
	r.mu.Unlock()
	if wait := time.Until(last.Add(interval)); wait > 0 {
		time.Sleep(wait)
	}
}

func (r *Reader) downloaded(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.lastDownload[name] = time.Now()
}

var (
	ErrGetTorrentUrlIsMagnet                   = fmt.Errorf("magnet or bt url is NOT supported")
	ErrGetTorrentUrlParseFail                  = fmt.Errorf("failed to parse torrent domain")
	ErrGetTorrentStdoutOutputNotSupportInShell = fmt.Errorf(`"-" arg can not be used in shell`)
)

// Read a torrent and return it's contents. torrent could be: local filename (e.g. abc.torrent),
// site torrent id (e.g. mteam.1234) or url (e.g. https://kp.m-team.cc/details.php?id=488424),
// or "-" to read torrent contents from os.Stdin.
// Params:
// forceLocal: force treat torrent as local filename. forceRemote: force treat torrent as site torrent id or url.
// ignoreParsingError: ignore torrent parsing error, in which case the returned tinfo may by nil.
// stdin: if not nil, use it as torrent contents when torrent == "-" instead of reading from os.Stdin.
// beforeDownload: a optional func that be called before downloading each torrent from remote,
// if the func return a non-nil error, will NOT do download and instead return that err.
// Return:
// siteInstance : if torrent is a site torrent, the created corresponding site instance.
// sitename & filename & id : if torrent is a site torrent, the downloaded torrent sitename & filename & id.
// isLocal: whether torrent is a local or remote torrent.
func (r *Reader) GetTorrentContent(inShell bool, torrent string, defaultSite string,
	forceLocal bool, forceRemote bool, stdin []byte, ignoreParsingError bool,
	beforeDownload func(sitename string, id string) error) (
	content []byte, tinfo *torrentutil.TorrentMeta, siteInstance site.Site, sitename string,
	filename string, id string, isLocal bool, err error) {
	isLocal = !forceRemote && (forceLocal || torrent == "-" || !util.IsUrl(torrent) && (strings.HasSuffix(
		util.TrimAnySuffix(torrent, constants.ProcessedFilenameSuffixes...), ".torrent")))
	// site torrent id or url
	if !isLocal {
		if util.IsPureTorrentUrl(torrent) {
			err = ErrGetTorrentUrlIsMagnet
			return
		}
		if err = r.config.Load(); err != nil {
			return
		}
		sitename = defaultSite
		if !util.IsUrl(torrent) {
			if i := strings.Index(torrent, "."); i != -1 {
				sitename = torrent[:i]
				id = torrent[i+1:]
			}
		} else if domain := util.GetUrlDomain(torrent); domain == "" {
			err = ErrGetTorrentUrlParseFail
			return
		} else {
			_sitename, lookupErr := r.sites.GuessSiteByDomain(domain, defaultSite)
			if lookupErr != nil {
				log.Tracef("Failed to find match site for %s: %v", domain, lookupErr)
			}
			if _sitename == "" {
				log.Tracef("Torrent %s: url does not match any site. will use provided default site", torrent)
			} else {
				sitename = _sitename
			}
		}
		if sitename == "" {
			log.Tracef("%s: no site found, try to download torrent from url directly", torrent)
			var urlObj *url.URL
			var httpClient *httpx.AzureSession
			var headers [][]string
			if urlObj, err = url.Parse(torrent); err != nil {
				err = fmt.Errorf("%s: no site found and url is invalid", torrent)
			} else if httpClient, headers, err = r.sites.HTTP("", &config.SiteConfigStruct{}); err != nil {
				err = fmt.Errorf("%s: no site found and failed to create public http client", torrent)
			} else {
				downloadUrl := torrent
				btsite := catalog.GetPublicSite(defaultSite, urlObj.Hostname())
				if btsite != nil {
					sitename = btsite.Name
					if btsite.TorrentUrlIdRegexp != nil {
						if m := btsite.TorrentUrlIdRegexp.FindStringSubmatch(torrent); m != nil {
							id = m[btsite.TorrentUrlIdRegexp.SubexpIndex("id")]
							downloadUrl = btsite.TorrentDownloadUrl
							downloadUrl = strings.ReplaceAll(downloadUrl, "{{id}}", id)
							downloadUrl = strings.ReplaceAll(downloadUrl, "{{domain}}", btsite.Domains[0])
							downloadUrl = strings.ReplaceAll(downloadUrl, "{{origin}}", urlObj.Scheme+"://"+urlObj.Host)
						}
					}
					log.Tracef("found public bittorrent site %s torrent download url %s", btsite.Name, downloadUrl)
				}
				if beforeDownload != nil {
					if err = beforeDownload(sitename, id); err != nil {
						return
					}
				}
				if btsite != nil && btsite.TorrentDownloadInterval > 0 {
					r.downloadWait(btsite.Name, time.Duration(btsite.TorrentDownloadInterval)*time.Millisecond)
				}
				var res *azuretls.Response
				var header http.Header
				if res, header, err = httpx.FetchUrlWithAzuretls(context.Background(), downloadUrl, httpClient, "", "", headers); err != nil {
					err = fmt.Errorf("%s: failed to fetch: %w", torrent, err)
				} else {
					content = res.Body
					filename = util.ExtractFilenameFromHttpHeader(header)
				}
				if sitename != "" {
					r.downloaded(sitename)
				}
			}
		} else {
			if beforeDownload != nil {
				if err = beforeDownload(sitename, id); err != nil {
					return
				}
			}
			siteInstance, err = r.sites.CreateSite(sitename)
			if err != nil {
				err = fmt.Errorf("failed to create site %s: %w", sitename, err)
				return
			}
			content, filename, id, err = siteInstance.DownloadTorrent(context.Background(), torrent)
			r.downloaded(sitename)
		}
	} else {
		if torrent == "-" {
			filename = ""
			if stdin != nil {
				content = stdin
			} else if inShell {
				err = ErrGetTorrentStdoutOutputNotSupportInShell
			} else {
				content, err = io.ReadAll(os.Stdin)
			}
		} else {
			filename = path.Base(torrent)
			var file *os.File
			if file, err = os.Open(torrent); err == nil {
				defer file.Close()
				var info fs.FileInfo
				if info, err = file.Stat(); err == nil && info.Size() >= constants.BIG_FILE_SIZE {
					fileHeader := make([]byte, constants.FILE_HEADER_CHUNK_SIZE)
					if _, err = io.ReadAtLeast(file, fileHeader, len(fileHeader)); err == nil {
						if util.BytesHasAnyStringPrefix(fileHeader, constants.TorrentFileMagicNumbers...) {
							_, err = file.Seek(0, 0)
						} else {
							err = fmt.Errorf("%s: header is NOT a valid .torrent contents", torrent)
						}
					}
				}
				if err == nil {
					content, err = io.ReadAll(file)
				}
			}
		}
	}
	if err != nil {
		return
	}
	if !util.BytesHasAnyStringPrefix(content, constants.TorrentFileMagicNumbers...) {
		err = fmt.Errorf("%s: is NOT a valid .torrent contents", torrent)
		return
	}
	if tinfo, err = torrentutil.ParseTorrent(content); err != nil {
		msg := fmt.Sprintf("%s: failed to parse torrent: %v", torrent, err)
		if ignoreParsingError {
			log.Debug(msg)
			err = nil
		} else {
			err = errors.New(msg)
		}
		return
	}
	if sitename == "" {
		if _sitename, err := r.sites.GuessSiteByTrackers(tinfo.Trackers, defaultSite); err != nil {
			log.Warnf("Failed to find match site for %s by trackers: %v", torrent, err)
		} else if _sitename != "" {
			sitename = _sitename
		} else if site := catalog.GetPublicSite(defaultSite, tinfo.Trackers...); site != nil {
			sitename = site.Name
		}
	}
	return
}
