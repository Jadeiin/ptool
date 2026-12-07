package cmd

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/influxdata/go-prompt"
	"github.com/spf13/cobra"

	"github.com/sagan/ptool/internal/app"
)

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

	for _, test := range []struct {
		root *commandLine
		name string
	}{{first, "first"}, {second, "second"}} {
		if err := test.root.session.Config.Load(); err != nil {
			t.Fatal(err)
		}
		for _, line := range []string{"brush ", "stats "} {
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
	if err := first.executeShellLine(`version "`); err == nil || !strings.Contains(err.Error(), "closing quote") {
		t.Fatalf("expected quote parse error, got %v", err)
	}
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

func TestLocalCommandsWithMalformedConfig(t *testing.T) {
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
	r.root.SetOut(io.Discard)
	for _, args := range [][]string{
		{"--config", configPath, "maketorrent", inputPath, "--output", torrentPath},
		{"parsetorrent", torrentPath, "--show-info-hash-only"},
		{"edittorrent", torrentPath, "--update-comment", "updated", "--force"},
		{"verifytorrent", torrentPath, "--content-path", inputPath, "--check"},
		{"hardlink", "cp", inputPath, filepath.Join(dir, "copy.txt")},
		{"hardlink", "torrent", torrentPath, "--content-path", inputPath},
		{"clientctl", "--parameters"},
	} {
		if err := r.dispatch(args, false); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	if err := r.dispatch([]string{"status"}, false); err == nil || !strings.Contains(err.Error(), "failed to read config file") {
		t.Fatalf("status: expected config error, got %v", err)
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
