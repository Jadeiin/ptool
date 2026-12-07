package transmission

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/sagan/ptool/internal/config"
)

func TestIncrementalTrackerChangesKeepFallbackTiers(t *testing.T) {
	calls := make(chan map[string]any, 3)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tag       int            `json:"tag"`
			Method    string         `json:"method"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("invalid RPC request: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "torrent-get":
			fmt.Fprintf(w, `{"tag":%d,"result":"success","arguments":{"torrents":[{"id":1,"trackers":[{"id":11,"announce":"https://old.example/announce","tier":0},{"id":12,"announce":"https://fallback.example/announce","tier":1}]}]}}`, req.Tag)
		case "torrent-set":
			if r.Header.Get(sessionIDHeader) == "" {
				w.Header().Set(sessionIDHeader, "fixture-session")
				w.WriteHeader(http.StatusConflict)
				return
			}
			calls <- req.Arguments
			_, _ = w.Write([]byte(`{"result":"success","arguments":{}}`))
		default:
			t.Errorf("unexpected RPC method %q", req.Method)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	conn, err := NewClient("local", &config.ClientConfigStruct{Url: server.URL}, &config.ConfigStruct{})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if err := conn.EditTorrentTracker("hash", "old.example", "new.example", true); err != nil {
		t.Fatal(err)
	}
	if err := conn.AddTorrentTrackers("hash", []string{"https://fallback.example/announce", "https://extra.example/announce"}, "", false); err != nil {
		t.Fatal(err)
	}
	if err := conn.RemoveTorrentTrackers("hash", []string{"https://old.example/announce"}); err != nil {
		t.Fatal(err)
	}

	for _, want := range []struct {
		field string
		value []any
	}{
		{"trackerReplace", []any{float64(11), "https://new.example/announce"}},
		{"trackerAdd", []any{"https://extra.example/announce"}},
		{"trackerRemove", []any{float64(11)}},
	} {
		select {
		case args := <-calls:
			if len(args) != 2 || !reflect.DeepEqual(args[want.field], want.value) {
				t.Fatalf("tracker update replaced unrelated tiers: %v", args)
			}
		default:
			t.Fatalf("missing %s call", want.field)
		}
	}
}
