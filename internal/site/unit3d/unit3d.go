package unit3d

// UNIT3D ( https://github.com/HDInnovations/UNIT3D-Community-Edition )
// JptvClub、莫妮卡、普斯特等站使用架构
// 种子下载链接格式：https://jptv.club/torrents/download/39683

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/httpx"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/site/transport"
	"github.com/sagan/ptool/internal/util"
)

type Site struct {
	Name        string
	Location    *time.Location
	SiteConfig  *config.SiteConfigStruct
	Config      *config.ConfigStruct
	HttpClient  *httpx.AzureSession
	HttpHeaders [][]string
}

// PublishTorrent implements site.Site.
func (usite *Site) PublishTorrent(contents []byte, metadata url.Values) (id string, err error) {
	return "", site.ErrUnimplemented
}

const (
	SELECTOR_USERNAME        = ".top-nav__username"
	SELECTOR_USER_UPLOADED   = ".ratio-bar__uploaded"
	SELECTOR_USER_DOWNLOADED = ".ratio-bar__downloaded"
)

func (usite *Site) GetDefaultHttpHeaders() [][]string {
	return usite.HttpHeaders
}

func (usite *Site) PurgeCache() {
}

func (usite *Site) GetName() string {
	return usite.Name
}

func (usite *Site) GetSiteConfig() *config.SiteConfigStruct {
	return usite.SiteConfig
}

func (usite *Site) GetStatus() (*site.Status, error) {
	doc, res, err := transport.GetUrlDocWithAzuretls(context.Background(), usite.SiteConfig.Url+"torrents", usite.HttpClient,
		usite.GetSiteConfig().Cookie, site.UserAgent(usite.SiteConfig, usite.Config), usite.GetDefaultHttpHeaders())
	if err != nil {
		return nil, err
	}
	if strings.Contains(res.Request.Url, "/login") {
		return nil, fmt.Errorf("not logined (cookie may has expired)")
	}
	userNameSelector := SELECTOR_USERNAME
	userUploadedSelector := SELECTOR_USER_UPLOADED
	userDownloadedSelector := SELECTOR_USER_DOWNLOADED
	if usite.SiteConfig.SelectorUserInfoUserName != "" {
		userNameSelector = usite.SiteConfig.SelectorUserInfoUserName
	}
	if usite.SiteConfig.SelectorUserInfoUploaded != "" {
		userUploadedSelector = usite.SiteConfig.SelectorUserInfoUploaded
	}
	if usite.SiteConfig.SelectorUserInfoDownloaded != "" {
		userDownloadedSelector = usite.SiteConfig.SelectorUserInfoDownloaded
	}
	usernameEl := doc.Find(userNameSelector)
	uploadedEl := doc.Find(userUploadedSelector)
	downloadedEl := doc.Find(userDownloadedSelector)
	userUploaded, _ := util.ExtractSizeStr(transport.DomSanitizedText(uploadedEl))
	userDownloaded, _ := util.ExtractSizeStr(transport.DomSanitizedText(downloadedEl))
	return &site.Status{
		UserName:       transport.DomSanitizedText(usernameEl),
		UserUploaded:   userUploaded,
		UserDownloaded: userDownloaded,
	}, nil
}

func (usite *Site) GetAllTorrents(ctx context.Context, sort string, desc bool, pageMarker string, baseUrl string) (
	torrents []*site.Torrent, nextPageMarker string, err error) {
	return nil, "", site.ErrUnimplemented
}

func (usite *Site) GetLatestTorrents(full bool) ([]*site.Torrent, error) {
	return nil, site.ErrUnimplemented
}

func (usite *Site) SearchTorrents(keyword string, baseUrl string) ([]*site.Torrent, error) {
	return nil, site.ErrUnimplemented
}

func (usite *Site) DownloadTorrent(ctx context.Context, torrentUrl string) (content []byte, filename string, id string, err error) {
	if !util.IsUrl(torrentUrl) {
		id = strings.TrimPrefix(torrentUrl, usite.GetName()+".")
		content, filename, err = usite.DownloadTorrentById(ctx, id)
		return
	}
	if !strings.Contains(torrentUrl, "/torrents/download/") {
		idRegexp := regexp.MustCompile(`torrents/(?P<id>\d+)\b`)
		if m := idRegexp.FindStringSubmatch(torrentUrl); m != nil {
			id = m[idRegexp.SubexpIndex("id")]
			content, filename, err = usite.DownloadTorrentById(ctx, id)
			return
		}
	}
	idRegexp := regexp.MustCompile(`/download/(?P<id>\d+)\b`)
	if m := idRegexp.FindStringSubmatch(torrentUrl); m != nil {
		id = m[idRegexp.SubexpIndex("id")]
	}
	content, filename, err = site.DownloadTorrentByURL(ctx, usite, usite.HttpClient, site.UserAgent(usite.SiteConfig, usite.Config), torrentUrl, id)
	return
}

func (usite *Site) DownloadTorrentById(ctx context.Context, id string) ([]byte, string, error) {
	torrentUrl := usite.SiteConfig.Url + "torrents/download/" + id
	return site.DownloadTorrentByURL(ctx, usite, usite.HttpClient, site.UserAgent(usite.SiteConfig, usite.Config), torrentUrl, id)
}

func NewSite(name string, siteConfig *config.SiteConfigStruct, config *config.ConfigStruct, pool *transport.Pool, options transport.Options) (site.Site, error) {
	if siteConfig.Cookie == "" {
		log.Warnf("Site %s has no cookie provided", name)
	}
	location, err := time.LoadLocation(siteConfig.GetTimezone())
	if err != nil {
		return nil, fmt.Errorf("invalid site timezone %s: %w", siteConfig.GetTimezone(), err)
	}
	httpClient, httpHeaders, err := pool.Session(name, siteConfig, config, options)
	if err != nil {
		return nil, fmt.Errorf("failed to create site http client: %w", err)
	}
	site := &Site{
		Name:        name,
		Location:    location,
		SiteConfig:  siteConfig,
		Config:      config,
		HttpClient:  httpClient,
		HttpHeaders: httpHeaders,
	}
	return site, nil
}
