package gazelle

// Gazelle ( https://github.com/WhatCD/Gazelle )
// WhatCD 开源的音乐站 private tracker。
// 种子下载链接：https://dicmusic.club/torrents.php?action=download&id=&authkey=&torrent_pass=
// (如果cookie有效，authkey 和 torrent_pass 可省略)
// 注意下载时的 id 与 torrent.php 页面url里的 id 不同，后者是当前音乐专辑的 id

import (
	"context"
	"fmt"
	"net/url"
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
func (gzsite *Site) PublishTorrent(contents []byte, metadata url.Values) (id string, err error) {
	return "", site.ErrUnimplemented
}

const (
	SELECTOR_USERNAME        = "#nav_userinfo"
	SELECTOR_USER_UPLOADED   = "#stats_seeding"
	SELECTOR_USER_DOWNLOADED = "#stats_leeching"
)

func (gzsite *Site) GetDefaultHttpHeaders() [][]string {
	return gzsite.HttpHeaders
}

func (gzsite *Site) PurgeCache() {
}

func (gzsite *Site) GetName() string {
	return gzsite.Name
}

func (gzsite *Site) GetSiteConfig() *config.SiteConfigStruct {
	return gzsite.SiteConfig
}

func (gzsite *Site) GetStatus() (*site.Status, error) {
	doc, _, err := transport.GetUrlDocWithAzuretls(context.Background(), gzsite.SiteConfig.Url+"torrents.php", gzsite.HttpClient,
		gzsite.GetSiteConfig().Cookie, site.UserAgent(gzsite.SiteConfig, gzsite.Config), gzsite.GetDefaultHttpHeaders())
	if err != nil {
		return nil, err
	}
	userNameSelector := SELECTOR_USERNAME
	userUploadedSelector := SELECTOR_USER_UPLOADED
	userDownloadedSelector := SELECTOR_USER_DOWNLOADED
	if gzsite.SiteConfig.SelectorUserInfoUserName != "" {
		userNameSelector = gzsite.SiteConfig.SelectorUserInfoUserName
	}
	if gzsite.SiteConfig.SelectorUserInfoUploaded != "" {
		userUploadedSelector = gzsite.SiteConfig.SelectorUserInfoUploaded
	}
	if gzsite.SiteConfig.SelectorUserInfoDownloaded != "" {
		userDownloadedSelector = gzsite.SiteConfig.SelectorUserInfoDownloaded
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

func (gzsite *Site) GetAllTorrents(ctx context.Context, sort string, desc bool, pageMarker string, baseUrl string) (
	torrents []*site.Torrent, nextPageMarker string, err error) {
	return nil, "", site.ErrUnimplemented
}

func (gzsite *Site) GetLatestTorrents(full bool) ([]*site.Torrent, error) {
	return nil, site.ErrUnimplemented
}

func (gzsite *Site) SearchTorrents(keyword string, baseUrl string) ([]*site.Torrent, error) {
	return nil, site.ErrUnimplemented
}

func (gzsite *Site) DownloadTorrent(ctx context.Context, torrentUrl string) (content []byte, filename string, id string, err error) {
	if !util.IsUrl(torrentUrl) {
		id = strings.TrimPrefix(torrentUrl, gzsite.GetName()+".")
		content, filename, err = gzsite.DownloadTorrentById(ctx, id)
		return
	}
	if urlObj, err := url.Parse(torrentUrl); err == nil {
		id = urlObj.Query().Get("id")
	}
	content, filename, err = site.DownloadTorrentByURL(ctx, gzsite, gzsite.HttpClient, site.UserAgent(gzsite.SiteConfig, gzsite.Config), torrentUrl, id)
	return
}

func (gzsite *Site) DownloadTorrentById(ctx context.Context, id string) ([]byte, string, error) {
	torrentUrl := gzsite.SiteConfig.Url + "torrents.php?action=download&id=" + id
	return site.DownloadTorrentByURL(ctx, gzsite, gzsite.HttpClient, site.UserAgent(gzsite.SiteConfig, gzsite.Config), torrentUrl, id)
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
