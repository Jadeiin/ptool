package stats

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLegacyStatisticsAndAppend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ptool_stats.txt")
	oldRecord := `{"ts":1720003600,"event":1,"data":{"client":"old-client","site":"old-site","category":"_brush","infoHash":"old","name":"old torrent","size":21500,"atime":1720000000,"uploaded":7200,"downloaded":3600,"msg":"removed"}}` + "\n"
	if err := os.WriteFile(path, []byte(oldRecord), 0600); err != nil {
		t.Fatal(err)
	}
	if err := AppendTorrentStats(path, 1720003600, 1, []*TorrentStat{{
		Client: "new-client", Site: "new-site", InfoHash: "new", Atime: 1720000000, Uploaded: 3600,
	}}); err != nil {
		t.Fatal(err)
	}
	db, err := NewDb(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var output bytes.Buffer
	db.ShowTrafficStats(&output, "old-client")
	if !strings.Contains(output.String(), "old-site") || !strings.Contains(output.String(), "<all time>") {
		t.Fatalf("old stats missing from report: %s", &output)
	}
	contents, err := os.ReadFile(path)
	if err != nil || !strings.HasPrefix(string(contents), oldRecord) || strings.Count(string(contents), "\n") != 2 {
		t.Fatalf("statistics append changed historical records: %v", err)
	}
}
