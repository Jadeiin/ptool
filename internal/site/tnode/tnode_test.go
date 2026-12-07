package tnode

import (
	"fmt"
	"io"
	"strings"
	"testing"

	http "github.com/Noooste/fhttp"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/site/transport"
)

type testTransport func(*http.Request) (*http.Response, error)

func (f testTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestPurgeCacheRefreshesCSRFToken(t *testing.T) {
	pool := transport.NewPool()
	t.Cleanup(pool.Close)
	instance, err := NewSite("test", &config.SiteConfigStruct{Url: "http://example.invalid/", Cookie: "fixture=1"},
		&config.ConfigStruct{SiteImpersonate: "none"}, pool, transport.Options{Proxy: "none"})
	if err != nil {
		t.Fatal(err)
	}
	site := instance.(*Site)
	site.HttpClient.Transport = &http.Transport{}
	var token string
	pageRequests := 0
	site.HttpClient.Transport.RegisterProtocol("http", testTransport(func(req *http.Request) (*http.Response, error) {
		status := http.StatusOK
		var body string
		switch req.URL.Path {
		case "/":
			pageRequests++
			body = fmt.Sprintf(`<meta name="x-csrf-token" content="%s">`, token)
		case "/api/user/getMainInfo":
			if req.Header.Get("x-csrf-token") != token {
				status, body = http.StatusForbidden, "expired token"
			} else {
				body = `{"data":{"username":"test-user"}}`
			}
		default:
			return nil, fmt.Errorf("unexpected request %s", req.URL.Path)
		}
		return &http.Response{StatusCode: status, ContentLength: int64(len(body)),
			Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	}))

	for _, current := range []string{"first-token", "rotated-token"} {
		token = current
		status, err := site.GetStatus()
		if err != nil || status.UserName != "test-user" {
			t.Fatalf("GetStatus with %s returned %v (%v)", token, status, err)
		}
		site.PurgeCache()
	}
	if pageRequests != 2 {
		t.Fatalf("expected two token fetches, got %d", pageRequests)
	}
}
