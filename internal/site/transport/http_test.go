package transport

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/httpx"
)

func TestRedirectKeepsCredentialsInOriginalOrigin(t *testing.T) {
	crossOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s|%s", r.Header.Get("Cookie"), r.Header.Get("Authorization"))
	}))
	defer crossOrigin.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/cross":
			http.Redirect(w, r, crossOrigin.URL+"/check", http.StatusFound)
		case "/same":
			http.Redirect(w, r, "/check", http.StatusFound)
		case "/check":
			fmt.Fprintf(w, "%s|%s", r.Header.Get("Cookie"), r.Header.Get("Authorization"))
		}
	}))
	defer origin.Close()
	pool := NewPool()
	defer pool.Close()
	session, headers, err := pool.Session("local", &config.SiteConfigStruct{Url: origin.URL}, &config.ConfigStruct{
		SiteImpersonate: "none",
	}, Options{Proxy: "none"})
	if err != nil {
		t.Fatal(err)
	}
	headers = append(headers, []string{"Authorization", "test-only"})
	for _, check := range []struct {
		path string
		want string
	}{{"/same", "marker=test|test-only"}, {"/cross", "|"}} {
		resp, _, err := httpx.FetchUrlWithAzuretls(t.Context(), origin.URL+check.path, session, "marker=test", "", headers)
		if err != nil {
			t.Fatalf("%s: %v", check.path, err)
		}
		if string(resp.Body) != check.want {
			t.Fatalf("%s received %q, want %q", check.path, resp.Body, check.want)
		}
	}
}
