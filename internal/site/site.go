package site

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"mime"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"text/template"

	"github.com/Masterminds/sprig/v3"
	"github.com/Noooste/azuretls-client"
	log "github.com/sirupsen/logrus"
	"golang.org/x/term"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/constants"
	"github.com/sagan/ptool/internal/httpx"
	"github.com/sagan/ptool/internal/util"
)

// @todo: considering changing it to interface
type Torrent struct {
	Name               string
	Description        string
	Id                 string // optional torrent id in the site
	InfoHash           string
	DownloadUrl        string
	DownloadMultiplier float64
	UploadMultiplier   float64
	DiscountEndTime    int64
	Time               int64 // torrent unix timestamp (seconds)
	Size               int64
	IsSizeAccurate     bool
	Seeders            int64
	Leechers           int64
	Snatched           int64
	HasHnR             bool     // true if has any type of HR
	IsActive           bool     // true if torrent is or had ever been downloaded / seeding
	IsCurrentActive    bool     // true if torrent is currently downloading / seeding. If true, so will be IsActive
	Paid               bool     // "付费"种子: (第一次)下载或汇报种子时扣除魔力/积分
	Bought             bool     // 适用于付费种子：已购买
	Neutral            bool     // 中性种子：不计算上传、下载、做种魔力
	Tags               []string // labels, e.g. category and other meta infos.
}

type Status struct {
	UserName            string
	UserDownloaded      int64
	UserUploaded        int64
	TorrentsSeedingCnt  int64
	TorrentsLeechingCnt int64
}

type Site interface {
	GetName() string
	// default sent http request headers
	GetDefaultHttpHeaders() [][]string
	GetSiteConfig() *config.SiteConfigStruct
	// download torrent by id (e.g. 12345), sitename.id (e.g. mteam.12345),
	// or absolute download url (e.g. https://kp.m-team.cc/download.php?id=12345).
	DownloadTorrent(ctx context.Context, url string) (content []byte, filename string, id string, err error)
	// download torrent by torrent id (e.g. "12345")
	DownloadTorrentById(ctx context.Context, id string) (content []byte, filename string, err error)
	GetLatestTorrents(full bool) ([]*Torrent, error)
	// sort: size|name|none(or "")
	GetAllTorrents(ctx context.Context, sort string, desc bool, pageMarker string, baseUrl string) (
		torrents []*Torrent, nextPageMarker string, err error)
	// can use "%s" as keyword placeholder in baseUrl
	SearchTorrents(keyword string, baseUrl string) ([]*Torrent, error)
	// Publish (upload) new torrent to site, return uploaded torrent id
	// Some keys in metadata should be handled specially:
	// If metadata contains "_dryrun", use dry run mode;
	PublishTorrent(contents []byte, metadata url.Values) (id string, err error)
	GetStatus() (*Status, error)
	PurgeCache()
}

var (
	// Error that indicates the feature is not implemented in current site.
	ErrUnimplemented = fmt.Errorf("not implemented yet")
)

func (ss *Status) Print(f io.Writer, name string, additionalInfo string) {
	fmt.Printf(constants.STATUS_FMT, "Site", name, fmt.Sprintf("↑: %s", util.BytesSizeAround(float64(ss.UserUploaded))),
		fmt.Sprintf("↓: %s", util.BytesSizeAround(float64(ss.UserDownloaded))), additionalInfo)
}

func PrintDummyStatus(f io.Writer, name string, info string) {
	if info != "" {
		info = "// " + info
	} else {
		info = "-"
	}
	fmt.Printf(constants.STATUS_FMT, "Site", name, "-", "-", info)
}

// Get real (number) id, removing sitename prefix
func (torrent *Torrent) ID() string {
	sitename, id, found := strings.Cut(torrent.Id, ".")
	if found {
		return id
	} else {
		return sitename
	}
}

func (torrent *Torrent) HasTag(tag string) bool {
	return slices.ContainsFunc(torrent.Tags, func(t string) bool {
		return strings.EqualFold(tag, t)
	})
}

// Return true if torrent has any tag of the tags list.
func (torrent *Torrent) HasAnyTag(tags []string) bool {
	return slices.ContainsFunc(tags, func(tag string) bool {
		return torrent.HasTag(tag)
	})
}

func (torrent *Torrent) MatchFilter(filter string) bool {
	if filter == "" || util.ContainsI(torrent.Name, filter) || util.ContainsI(torrent.Description, filter) {
		return true
	}
	return false
}

// Check if (seems) as a valid site status
func (status *Status) IsOk() bool {
	return status.UserName != "" || status.UserDownloaded > 0 || status.UserUploaded > 0
}

// Matches if any filter in list matches
func (torrent *Torrent) MatchFiltersOr(filters []string) bool {
	return slices.ContainsFunc(filters, func(filter string) bool {
		return torrent.MatchFilter(filter)
	})
}

// Matches if every list of filtersArray is successed with MatchFiltersOr().
// If filtersArray is empty, return true.
func (torrent *Torrent) MatchFiltersAndOr(filtersArray [][]string) bool {
	matched := true
	for _, includes := range filtersArray {
		if !torrent.MatchFiltersOr(includes) {
			matched = false
			break
		}
	}
	return matched
}

func PrintTorrents(output io.Writer, torrents []*Torrent, filter string, now int64,
	noHeader bool, dense bool, scores map[string]float64) {
	width, _, _ := term.GetSize(int(os.Stdout.Fd()))
	if width < config.SITE_TORRENTS_WIDTH {
		width = config.SITE_TORRENTS_WIDTH
	}
	widthExcludingName := 0
	widthName := 0
	if scores == nil {
		widthExcludingName = 89 // 6+11+19+4+4+4+23+2+8*2
		widthName = width - widthExcludingName
		if !noHeader {
			fmt.Fprintf(output, "%-*s  %6s  %-11s  %-19s  %4s  %4s  %4s  %-23s  %2s\n",
				widthName, "Name", "Size", "Free", "Time", "↑S", "↓L", "✓C", "ID", "P")
		}
	} else {
		widthExcludingName = 96 // 6+11+19+4+4+4+23+5+2+9*2
		widthName = width - widthExcludingName
		if !noHeader {
			fmt.Fprintf(output, "%-*s  %6s  %-11s  %-19s  %4s  %4s  %4s  %-23s  %5s  %2s\n",
				widthName, "Name", "Size", "Free", "Time", "↑S", "↓L", "✓C", "ID", "Score", "P")
		}
	}
	for _, torrent := range torrents {
		if filter != "" && !torrent.MatchFilter(filter) {
			continue
		}
		freeStr := ""
		if torrent.HasHnR {
			freeStr += "!"
		}
		if torrent.Paid {
			freeStr += "$"
		}
		if torrent.DownloadMultiplier == 0 {
			freeStr += "✓"
		} else {
			freeStr += "✕"
		}
		if torrent.DiscountEndTime > 0 {
			freeStr += fmt.Sprintf("(%s)", util.FormatDuration(torrent.DiscountEndTime-now))
		}
		if torrent.UploadMultiplier > 1 {
			freeStr = fmt.Sprintf("%1.1f", torrent.UploadMultiplier) + freeStr
		}
		if torrent.Neutral {
			freeStr += "N"
		} else if torrent.DownloadMultiplier == 0 && torrent.UploadMultiplier == 0 {
			freeStr += "Z"
		}
		name := torrent.Name
		process := "-"
		if torrent.IsActive {
			if torrent.IsCurrentActive {
				process = "*%"
			} else {
				process = "✓"
			}
		}
		if dense && (torrent.Description != "" || len(torrent.Tags) > 0) {
			name += " //"
			if torrent.Description != "" {
				name += " " + torrent.Description
			}
			if len(torrent.Tags) > 0 {
				name += fmt.Sprintf(" [%s]", strings.Join(util.Map(torrent.Tags, strconv.Quote), ", "))
			}
		}
		remain := util.PrintStringInWidth(output, name, int64(widthName), true)
		if scores == nil {
			fmt.Fprintf(output, "  %6s  %-11s  %-19s  %4d  %4d  %4d  %-23s  %2s\n",
				util.BytesSizeAround(float64(torrent.Size)),
				freeStr,
				util.FormatTime(torrent.Time),
				torrent.Seeders,
				torrent.Leechers,
				torrent.Snatched,
				torrent.Id,
				process,
			)
		} else {
			fmt.Fprintf(output, "  %6s  %-11s  %-19s  %4s  %4s  %4s  %-23s  %5.0f  %2s\n",
				util.BytesSizeAround(float64(torrent.Size)),
				freeStr,
				util.FormatTime(torrent.Time),
				fmt.Sprint(torrent.Seeders),
				fmt.Sprint(torrent.Leechers),
				fmt.Sprint(torrent.Snatched),
				torrent.Id,
				scores[torrent.Id],
				process,
			)
		}
		if dense {
			for {
				remain = strings.TrimSpace(remain)
				if remain == "" {
					break
				}
				remain = util.PrintStringInWidth(output, remain, int64(widthName), true)
				fmt.Fprintf(output, "\n")
			}
		}
	}
}

// return site ua from siteConfig and globalConfig
func UserAgent(siteConfig *config.SiteConfigStruct, global *config.ConfigStruct) string {
	if siteConfig.UserAgent != "" {
		return siteConfig.UserAgent
	}
	return global.SiteUserAgent
}

// General download torrent func. Return torrentContent, filename, err
func DownloadTorrentByURL(ctx context.Context, siteInstance Site, httpClient *httpx.AzureSession, userAgent, torrentUrl, torrentId string) (
	[]byte, string, error) {
	res, header, err := httpx.FetchUrlWithAzuretls(ctx, torrentUrl, httpClient,
		siteInstance.GetSiteConfig().Cookie, userAgent, siteInstance.GetDefaultHttpHeaders())
	if err != nil {
		return nil, "", fmt.Errorf("failed to fetch torrents from site: %w", err)
	}
	mimeType, _, _ := mime.ParseMediaType(header.Get("content-type"))
	if mimeType != "" && mimeType != "application/octet-stream" && mimeType != "application/x-bittorrent" {
		return nil, "", fmt.Errorf("server return invalid content-type: %s", mimeType)
	}
	filename := util.ExtractFilenameFromHttpHeader(header)
	filenamePrefix := siteInstance.GetName()
	if torrentId != "" {
		filenamePrefix += "." + torrentId
	}
	if filename != "" {
		filename = fmt.Sprintf("%s.%s", filenamePrefix, filename)
	} else {
		filename = fmt.Sprintf("%s.torrent", filenamePrefix)
	}
	return res.Body, filename, err
}

var uploadTemplateFuncs = func() template.FuncMap {
	funcs := sprig.TxtFuncMap()
	return template.FuncMap{
		"get":       funcs["get"],
		"has":       funcs["has"],
		"join":      funcs["join"],
		"regexFind": funcs["regexFind"],
		"hasTag": func(tag string, tags any) bool {
			switch tags := tags.(type) {
			case []string:
				return slices.Contains(tags, tag)
			case string:
				return strings.Contains(tags, tag)
			default:
				return false
			}
		},
	}
}()

func renderUploadField(source string, data map[string]any, required bool) (string, error) {
	tmpl := template.New("publish").Funcs(uploadTemplateFuncs)
	if required {
		tmpl.Option("missingkey=error")
	}
	tmpl, err := tmpl.Parse(source)
	if err != nil {
		return "", err
	}
	var output strings.Builder
	if err := tmpl.Execute(&output, data); err != nil {
		return "", err
	}
	return strings.TrimSpace(output.String()), nil
}

// Do a multipart/form type post request to upload torrent to site, return site response.
// metadata is used as context when rendering payloadTemplate, the rendered payload be posted to site.
// All values in payload will be TrimSpaced.
// Some metadata names are specially handled:
//
//	_cover : cover image file path, got uploaded to site image server then replaced with uploaded img url.
//	_images (array) : images other than cover, processed similar with _cover but rendered as slice.
//	_raw_* : direct raw data that will be rendered and added to payload.
//	_site_<sitename>_* : site specific raw data.
//	_array_keys : variable of these keys are rendered as array.
func UploadTorrent(siteInstance Site, httpClient *httpx.AzureSession, uploadUrl string, contents []byte,
	metadata url.Values, fallbackPayloadTemplate map[string]string) (res *azuretls.Response, err error) {
	metadataRaw := map[string]any{}
	for key := range metadata {
		if slices.Contains(metadata[constants.METADATA_KEY_ARRAY_KEYS], key) {
			metadataRaw[key] = metadata[key]
		} else {
			metadataRaw[key] = metadata.Get(key)
		}
	}

	siteConfig := siteInstance.GetSiteConfig()
	payloadTemplate := siteConfig.UploadTorrentPayload
	if payloadTemplate == nil {
		payloadTemplate = fallbackPayloadTemplate
	}
	payloadTemplate = util.AssignMap(map[string]string{}, payloadTemplate, siteConfig.UploadTorrentAdditionalPayload)
	// Site-specific metadata overrides the shared raw fields.
	for _, prefix := range []string{"_raw_", "_site_" + siteInstance.GetName() + "_"} {
		for key := range metadata {
			if field, ok := strings.CutPrefix(key, prefix); ok && field != "" {
				payloadTemplate[field] = metadata.Get(key)
			}
		}
	}

	coverFile := metadata.Get(constants.METADATA_KEY_COVER)
	imgPlaceholderPrefix := "$$PTOOL_PUBLISH_IMG_"
	// rendering occurs before images got uploaded, so use placeholders for now,
	// then replace them with uploaded image url in the later.
	// The con is image urls must be rendered literally inside payload templates.
	if coverFile != "" {
		metadataRaw[constants.METADATA_KEY_COVER] = imgPlaceholderPrefix + coverFile
	}
	if metadata.Has(constants.METADATA_KEY_IMAGES) {
		var images []string
		for _, imageFile := range metadata[constants.METADATA_KEY_IMAGES] {
			if imageFile == coverFile {
				continue
			}
			images = append(images, imgPlaceholderPrefix+imageFile)
		}
		metadataRaw[constants.METADATA_KEY_IMAGES] = images
	}
	var requiredFields []string
	if keys := siteConfig.UploadTorrentPayloadRequiredKeys; keys != constants.NONE {
		requiredFields = util.SplitCsv(keys)
	}
	payload := url.Values{}
	for key, source := range payloadTemplate {
		value, err := renderUploadField(source, metadataRaw, slices.Contains(requiredFields, key))
		if err != nil {
			return nil, fmt.Errorf("failed to render %s: %w", key, err)
		}
		payload.Set(key, value)
	}

	log.Debugf("Publish torrent payload: %v", payload)
	for _, key := range requiredFields {
		if payload.Get(key) == "" {
			return nil, fmt.Errorf("required payload %s is not found or is empty", key)
		}
	}

	// upload images.
	if coverFile != "" || metadata.Has(constants.METADATA_KEY_IMAGES) {
		if siteInstance.GetSiteConfig().ImageUploadUrl == "" {
			return nil, fmt.Errorf("imageUploadUrl is not configured, can not upload image")
		}
		var headers = [][]string{
			{"Referer", siteInstance.GetSiteConfig().ImageUploadUrl},
		}
		headers = append(headers, siteInstance.GetDefaultHttpHeaders()...)
		headers = append(headers, siteInstance.GetSiteConfig().ImageUploadHeaders...)
		headers = httpx.GetHttpReqHeaders(headers, "", "")
		var imageUploadPayload url.Values
		if siteInstance.GetSiteConfig().ImageUploadPayload != "" {
			imageUploadPayload, err = url.ParseQuery(siteInstance.GetSiteConfig().ImageUploadPayload)
			if err != nil {
				return nil, fmt.Errorf("invalid imageUploadPayload: %w", err)
			}
		}
		var images []string
		if coverFile != "" {
			images = append(images, coverFile)
		}
		images = append(images, metadata[constants.METADATA_KEY_IMAGES]...)
		for _, image := range images {
			if metadata.Has(constants.METADATA_KEY_DRY_RUN) {
				return nil, constants.ErrDryRun
			}
			imageUrl, err := httpx.PostUploadFileForUrl(httpClient, siteInstance.GetSiteConfig().ImageUploadUrl, image,
				nil, siteInstance.GetSiteConfig().ImageUploadFileField, imageUploadPayload, headers,
				siteInstance.GetSiteConfig().ImageUploadResponseUrlField)
			if err != nil {
				return nil, fmt.Errorf("failed to upload image %q: %w", image, err)
			}
			log.Debugf("uploaded image %q: url=%s", image, imageUrl)
			for key := range payload {
				value := payload.Get(key)
				newvalue := strings.ReplaceAll(value, imgPlaceholderPrefix+image, imageUrl)
				if newvalue != value {
					payload.Set(key, newvalue)
				}
			}
		}
	}
	if metadata.Has(constants.METADATA_KEY_DRY_RUN) {
		return nil, constants.ErrDryRun
	}
	headers := httpx.GetHttpReqHeaders(siteInstance.GetDefaultHttpHeaders(), siteInstance.GetSiteConfig().Cookie, "")
	if siteInstance.GetSiteConfig().Type == "nexusphp" {
		headers.Set("Referer", siteInstance.GetSiteConfig().ParseSiteUrl("upload.php", false))
	}
	return httpx.PostUploadFile(httpClient, uploadUrl, "a.torrent", bytes.NewReader(contents), "file",
		payload, headers)
}
