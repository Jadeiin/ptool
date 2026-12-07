package httpx

import (
	"net/http"
	"testing"
	"time"

	"github.com/sagan/ptool/internal/constants"
)

func TestNewHTTPClient(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://api.example.com/test", nil)
	if err != nil {
		t.Fatal(err)
	}

	defaultClient, err := NewHTTPClient("", 0)
	if err != nil || defaultClient != http.DefaultClient {
		t.Fatalf("empty proxy with zero timeout should return DefaultClient, got %v, err=%v", defaultClient, err)
	}

	timedClient, err := NewHTTPClient(constants.ENV_PROXY, 5*time.Second)
	if err != nil || timedClient.Transport != nil || timedClient.Timeout != 5*time.Second {
		t.Fatalf("env proxy should reuse default transport with timeout, got %+v, err=%v", timedClient, err)
	}

	noneClient, err := NewHTTPClient(constants.NONE, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer noneClient.CloseIdleConnections()
	if tr := noneClient.Transport.(*http.Transport); tr.Proxy != nil {
		t.Fatalf("proxy=%q must disable Proxy func", constants.NONE)
	}

	customClient, err := NewHTTPClient("http://127.0.0.1:1080", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer customClient.CloseIdleConnections()
	gotProxy, err := customClient.Transport.(*http.Transport).Proxy(req)
	if err != nil || gotProxy == nil || gotProxy.String() != "http://127.0.0.1:1080" {
		t.Fatalf("custom proxy = %v, err=%v", gotProxy, err)
	}

	if _, err := NewHTTPClient("://bad-proxy", 0); err == nil {
		t.Fatal("expected invalid proxy URL to fail")
	}
}
