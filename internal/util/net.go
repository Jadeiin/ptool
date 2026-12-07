package util

import (
	"errors"
	"mime"
	"net"
	"net/http"
	"net/url"
)

const (
	// header 占位符。用于保证实际发送 headers 的顺序
	HTTP_HEADER_PLACEHOLDER = "\n"
)

func ParseUrlHostname(urlStr string) string {
	hostname := ""
	url, err := url.Parse(urlStr)
	if err == nil {
		hostname = url.Hostname()
	}
	return hostname
}

func MatchUrlWithHostOrUrl(urlStr string, hostOrUrl string) bool {
	if IsUrl(hostOrUrl) {
		return urlStr == hostOrUrl
	} else {
		urlObj, err := url.Parse(urlStr)
		return err == nil && urlObj.Host == hostOrUrl
	}
}

// Extract filename from http response "Content-Disposition: attachment; filename=..." header
func ExtractFilenameFromHttpHeader(header http.Header) (filename string) {
	if _, params, err := mime.ParseMediaType(header.Get("content-disposition")); err == nil {
		unescapedFilename, err := url.QueryUnescape(params["filename"])
		if err == nil {
			filename = unescapedFilename
		}
	}
	return
}

// Check any error in the err tree is net.Error
func AsNetworkError(err error) bool {
	// errors.As can not be used to against interface. So we must DIY.
	// See https://github.com/golang/go/issues/49177 .
	for err != nil {
		if _, ok := err.(net.Error); ok {
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}
