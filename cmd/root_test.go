package cmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	http "github.com/Noooste/fhttp"
	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/site/nexusphp"
)

func TestRootAcceptsPreloadedRelativeConfig(t *testing.T) {
	t.Chdir(t.TempDir())
	const path = "ptool.toml"
	if err := os.WriteFile(path, []byte("brushEnableStats = true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	session := app.NewSession(path)
	t.Cleanup(func() { session.Close() })
	if err := session.Config.Load(); err != nil {
		t.Fatal(err)
	}
	root := NewRoot(session)
	root.SetOut(io.Discard)
	root.SetArgs([]string{"version"})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if err := session.Config.SetPath("other.toml"); err == nil {
		t.Fatal("preloaded session accepted a different config path")
	}
}

func TestRootAppliesTimezoneAndKeepsProxyEnvClean(t *testing.T) {
	previousLocal := time.Local
	t.Cleanup(func() { time.Local = previousLocal })
	t.Setenv("TZ", "UTC")
	t.Setenv("HTTP_PROXY", "http://env-proxy.invalid:8080")
	t.Setenv("HTTPS_PROXY", "http://env-proxy.invalid:8080")
	time.Local = time.UTC

	dir := t.TempDir()
	path := filepath.Join(dir, "ptool.toml")
	session := app.NewSession(path)
	t.Cleanup(func() { session.Close() })
	root := NewRoot(session)
	root.SetOut(io.Discard)
	var gotLocal, gotTZ string
	root.AddCommand(&cobra.Command{Use: "check", Run: func(*cobra.Command, []string) {
		gotLocal = time.Local.String()
		gotTZ = os.Getenv("TZ")
	}})
	root.SetArgs([]string{
		"--timezone", "Asia/Shanghai",
		"--lock", filepath.Join(dir, "run.lock"),
		"--proxy", "http://override.invalid:1080",
		"check",
	})
	if err := root.Execute(); err != nil {
		t.Fatal(err)
	}
	if gotLocal != "Asia/Shanghai" || gotTZ != "Asia/Shanghai" {
		t.Fatalf("timezone not applied: Local=%q TZ=%q", gotLocal, gotTZ)
	}
	if os.Getenv("HTTP_PROXY") != "http://env-proxy.invalid:8080" || os.Getenv("HTTPS_PROXY") != "http://env-proxy.invalid:8080" {
		t.Fatalf("lock + --proxy mutated process proxy env: HTTP_PROXY=%q HTTPS_PROXY=%q",
			os.Getenv("HTTP_PROXY"), os.Getenv("HTTPS_PROXY"))
	}

	invalid := app.NewSession(path)
	t.Cleanup(func() { invalid.Close() })
	badRoot := NewRoot(invalid)
	badRoot.SetArgs([]string{"--timezone", "Invalid/Zone", "version"})
	if err := badRoot.Execute(); err == nil || !strings.Contains(err.Error(), "invalid --timezone") {
		t.Fatalf("expected invalid timezone error, got %v", err)
	}
}

func TestIndependentRootsAndShellDispatch(t *testing.T) {
	first := newTestCommandLine(t, "first")
	second := newTestCommandLine(t, "second")

	for _, command := range []string{"brush", "iyuu xseed", "reseed match", "cookiecloud sync", "hardlink torrent"} {
		for _, root := range []*commandLine{first, second} {
			found, remaining, err := root.root.Find(strings.Fields(command))
			if err != nil || len(remaining) != 0 || found.CommandPath() != "ptool "+command {
				t.Fatalf("cannot find %s: %v %v", command, remaining, err)
			}
		}
	}

	hardlink, _, err := first.root.Find([]string{"hardlink", "torrent"})
	if err != nil || hardlink.Flags().Lookup("content-path") == nil ||
		hardlink.Flags().Lookup("link-save-path") == nil {
		t.Fatalf("hardlink torrent lost its path flags: %v", err)
	}

	for _, test := range []struct {
		root *commandLine
		name string
	}{{first, "first"}, {second, "second"}} {
		// Use the session configuration to complete dynamic client names.
		if err := test.root.session.Config.Load(); err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{"brush ", "stats ", "stats _ "} {
			buffer := prompt.NewBuffer()
			buffer.InsertText(line, false, true)
			suggestions := test.root.shellSuggestions(buffer.Document())
			if !slices.ContainsFunc(suggestions, func(s prompt.Suggest) bool { return s.Text == test.name }) {
				t.Fatalf("completion for %q must suggest %s: %v", line, test.name, suggestions)
			}
		}
	}

	var firstOut, secondOut bytes.Buffer
	first.root.SetOut(&firstOut)
	second.root.SetOut(&secondOut)
	first.root.SetErr(&firstOut)
	second.root.SetErr(&secondOut)
	if err := first.dispatch([]string{"version", "--json"}, true); err != nil {
		t.Fatal(err)
	}
	if err := second.dispatch([]string{"version"}, true); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(firstOut.Bytes()) || !strings.HasPrefix(secondOut.String(), "ptool ") {
		t.Fatalf("flag values leaked: first=%q second=%q", &firstOut, &secondOut)
	}

	first.session.InShell = true
	first.root.PersistentFlags().Bool(persistFlagValuesFlag, false, "")
	firstOut.Reset()
	if err := first.executeShellLine("version"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(firstOut.String(), "ptool ") {
		t.Fatalf("flag value survived shell reset: %q", &firstOut)
	}
	firstOut.Reset()
	if err := first.executeShellLine("version --json --persist-flag-values"); err != nil {
		t.Fatal(err)
	}
	firstOut.Reset()
	if err := first.executeShellLine("version"); err != nil {
		t.Fatal(err)
	}
	if !json.Valid(firstOut.Bytes()) {
		t.Fatalf("expected --json to persist: %q", &firstOut)
	}
	history, err := first.history.Load()
	if err != nil || len(history) != 3 {
		t.Fatalf("history=%v err=%v", history, err)
	}
}

func TestAliasAndRunUseSessionArguments(t *testing.T) {
	r := newTestCommandLine(t, "first")
	var output bytes.Buffer
	r.root.SetOut(&output)
	r.root.SetErr(&output)
	original := slices.Clone(os.Args)
	for _, args := range [][]string{
		{"alias", "ver"},
		{"ver"},
		{"run", "alias ver"},
		{"run", "ver"},
	} {
		output.Reset()
		if err := r.dispatch(args, true); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		if !strings.Contains(output.String(), r.session.Config.Path()) {
			t.Fatalf("%v: %q", args, &output)
		}
	}
	if err := r.dispatch([]string{"run", "missingcmd"}, true); err == nil ||
		!strings.Contains(err.Error(), "missingcmd") {
		t.Fatalf("expected missingcmd error, got %v", err)
	}
	if !slices.Equal(original, os.Args) {
		t.Fatal("dispatch modified os.Args")
	}
}

func TestMalformedShellLineDoesNotDispatch(t *testing.T) {
	r := newTestCommandLine(t, "local")
	r.session.InShell = true
	r.root.PersistentFlags().Bool(persistFlagValuesFlag, false, "")
	var output bytes.Buffer
	r.root.SetErr(&output)
	original := os.Args
	os.Args = []string{"ptool", "shell"}
	t.Cleanup(func() { os.Args = original })

	err := r.executeShellLine(`version "`)
	if err == nil || !strings.Contains(err.Error(), "closing quote") {
		t.Fatalf("expected a quote parse error, got %v", err)
	}
	if !strings.Contains(output.String(), err.Error()) {
		t.Fatalf("parse error missing from shell output: %q", &output)
	}
	if r.started {
		t.Fatal("malformed input dispatched a command")
	}
}

type shellListingTransport func(*http.Request) (*http.Response, error)

func (f shellListingTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestShellRefreshesSiteData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chosen.toml")
	settings := `siteImpersonate = "none"
[[sites]]
name = "test-site"
type = "nexusphp"
url = "http://example.invalid/"
cookie = "fixture=1"
proxy = "none"
`
	if err := os.WriteFile(path, []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	r := newCommandLine(app.NewSession(path))
	t.Cleanup(r.close)
	r.session.InShell = true
	r.root.PersistentFlags().Bool(persistFlagValuesFlag, false, "")
	instance, err := r.session.Sites.CreateSite("test-site")
	if err != nil {
		t.Fatal(err)
	}
	var name string
	requests := 0
	transport := &http.Transport{}
	transport.RegisterProtocol("http", shellListingTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		body := fmt.Sprintf(`<table class="torrents"><tbody><tr><td>Name</td></tr><tr><td>`+
			`<a href="details.php?id=1">%s</a><a href="download.php?id=1">Download</a>`+
			`</td></tr></tbody></table>`, name)
		return &http.Response{StatusCode: http.StatusOK, ContentLength: int64(len(body)),
			Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	}))
	instance.(*nexusphp.Site).HttpClient.Transport = transport
	for i, latest := range []string{"First release", "Second release"} {
		name = latest
		if err := r.executeShellLine("status test-site -t"); err != nil {
			t.Fatal(err)
		}
		torrents, err := instance.GetLatestTorrents(false)
		if err != nil || len(torrents) != 1 || torrents[0].Name != latest {
			t.Fatalf("expected %q after status, got %v (%v)", latest, torrents, err)
		}
		if requests != i+1 {
			t.Fatalf("status must fetch its list once, got %d total requests", requests)
		}
	}
}

func TestLocalTorrentCommandsWithMalformedConfig(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "malformed.toml")
	inputPath := filepath.Join(dir, "media.txt")
	torrentPath := filepath.Join(dir, "media.torrent")
	if err := os.WriteFile(configPath, []byte("[broken\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inputPath, []byte("local content\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r := newCommandLine(app.NewSession(""))
	t.Cleanup(r.close)
	for _, args := range [][]string{
		{"--config", configPath, "maketorrent", inputPath, "--output", torrentPath},
		{"parsetorrent", torrentPath, "--show-info-hash-only"},
		{"edittorrent", torrentPath, "--update-comment", "updated", "--force"},
		{"verifytorrent", torrentPath, "--content-path", inputPath, "--check"},
		{"hardlink", "cp", inputPath, filepath.Join(dir, "copy.txt")},
		{"hardlink", "torrent", torrentPath, "--content-path", inputPath},
	} {
		if err := r.dispatch(args, false); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	for _, locator := range []string{"test.1", "https://example.invalid/download.torrent"} {
		_, _, _, _, _, _, _, err := r.session.Torrents.GetTorrentContent(false, locator, "", false, false, nil, false, nil)
		if err == nil || !strings.Contains(err.Error(), "failed to read config file") {
			t.Fatalf("%s: expected config error, got %v", locator, err)
		}
	}
	if err := r.dispatch([]string{"status"}, false); err == nil || !strings.Contains(err.Error(), "failed to read config file") {
		t.Fatalf("status: expected config error, got %v", err)
	}
}

func TestClientctlParametersWithMalformedConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "malformed.toml")
	if err := os.WriteFile(path, []byte("[broken\n"), 0600); err != nil {
		t.Fatal(err)
	}
	r := newCommandLine(app.NewSession(path))
	t.Cleanup(r.close)
	var output bytes.Buffer
	r.root.SetOut(&output)
	if err := r.dispatch([]string{"clientctl", "--parameters"}, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(output.String(), "global_download_speed_limit") {
		t.Fatalf("missing client parameters: %q", &output)
	}
	if err := r.dispatch([]string{"clientctl", "local", "save_path", "--parameters=false"}, false); err == nil ||
		!strings.Contains(err.Error(), "failed to read config file") {
		t.Fatalf("client lookup should report the malformed config, got %v", err)
	}
}

func newTestCommandLine(t *testing.T, name string) *commandLine {
	t.Helper()
	configPath := filepath.Join(t.TempDir(), "custom.toml")
	settings := "[[clients]]\nname = \"" + name + "\"\ntype = \"qbittorrent\"\n" +
		"[[aliases]]\nname = \"ver\"\ncmd = \"version\"\n"
	if err := os.WriteFile(configPath, []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
	r := newCommandLine(app.NewSession(configPath))
	t.Cleanup(r.close)
	return r
}
