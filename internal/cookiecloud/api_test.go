package cookiecloud

import (
	"net/http"
	"testing"

	"github.com/sagan/ptool/internal/constants"
)

func TestNewHTTPClientProxy(t *testing.T) {
	req, err := http.NewRequest(http.MethodGet, "https://cookiecloud.example.com/get/u1", nil)
	if err != nil {
		t.Fatal(err)
	}

	envClient, err := newHTTPClient("", 5)
	if err != nil {
		t.Fatal(err)
	}
	if envClient.Transport != nil {
		t.Fatalf("default proxy should reuse DefaultTransport, got %T", envClient.Transport)
	}

	noneClient, err := newHTTPClient(constants.NONE, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer noneClient.CloseIdleConnections()
	if noneClient.Transport.(*http.Transport).Proxy != nil {
		t.Fatalf("proxy=%q must disable proxy transport, got non-nil Proxy func", constants.NONE)
	}

	customClient, err := newHTTPClient("http://127.0.0.1:1080", 5)
	if err != nil {
		t.Fatal(err)
	}
	defer customClient.CloseIdleConnections()
	gotProxy, err := customClient.Transport.(*http.Transport).Proxy(req)
	if err != nil || gotProxy == nil || gotProxy.String() != "http://127.0.0.1:1080" {
		t.Fatalf("custom proxy = %v, err=%v", gotProxy, err)
	}
}
