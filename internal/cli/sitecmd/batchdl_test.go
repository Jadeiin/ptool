package sitecmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/sagan/ptool/internal/app"
	"github.com/sagan/ptool/internal/cli/suggest"
	"github.com/sagan/ptool/internal/config"
	"github.com/sagan/ptool/internal/site"
	"github.com/sagan/ptool/internal/site/transport"
)

const (
	batchSignalTestMode   = "PTOOL_TEST_BATCH_SIGNAL_MODE"
	batchSignalTestConfig = "PTOOL_TEST_BATCH_SIGNAL_CONFIG"
)

func TestBatchSignals(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not support sending these signals to a subprocess")
	}
	if mode := os.Getenv(batchSignalTestMode); mode != "" {
		runBatchSignalChild(t, mode)
		return
	}
	path := filepath.Join(t.TempDir(), "batch.toml")
	if err := os.WriteFile(path, []byte("[[sites]]\nname='fixture'\ntype='fake'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		mode        string
		firstSignal os.Signal
		want        string
	}{
		{"interrupt", os.Interrupt, "shutdown=false"},
		{"terminate", syscall.SIGTERM, "shutdown=true"},
		{"force", syscall.SIGTERM, "canceled"},
	} {
		t.Run(check.mode, func(t *testing.T) {
			timeout, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(timeout, os.Args[0], "-test.run=^TestBatchSignals$")
			cmd.Env = append(os.Environ(), batchSignalTestMode+"="+check.mode, batchSignalTestConfig+"="+path)
			output, err := cmd.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if cmd.ProcessState == nil {
					_ = cmd.Process.Kill()
					_ = cmd.Wait()
				}
			})
			lines := bufio.NewScanner(output)
			if !lines.Scan() || lines.Text() != "ready" {
				t.Fatalf("expected child to be ready, got %q (%v)", lines.Text(), lines.Err())
			}
			if err := cmd.Process.Signal(check.firstSignal); err != nil {
				t.Fatal(err)
			}
			if !lines.Scan() || lines.Text() != check.want {
				t.Fatalf("expected %q after %v, got %q (%v)", check.want, check.firstSignal, lines.Text(), lines.Err())
			}
			if check.mode != "force" {
				if err := cmd.Wait(); err != nil {
					t.Fatal(err)
				}
				return
			}
			if err := cmd.Process.Signal(os.Interrupt); err != nil {
				t.Fatal(err)
			}
			var exitErr *exec.ExitError
			if err := cmd.Wait(); !errors.As(err, &exitErr) || exitErr.ExitCode() != 130 {
				t.Fatalf("second signal should force exit 130, got %v", err)
			}
		})
	}
}

func runBatchSignalChild(t *testing.T, mode string) {
	t.Helper()
	promptSignals := make(chan os.Signal, 2)
	signal.Notify(promptSignals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(promptSignals)

	session := app.NewSession(os.Getenv(batchSignalTestConfig))
	session.InShell = true
	session.Sites.Close()
	session.Sites = site.NewManager(session.Config, transport.NewPool(), map[string]site.Factory{
		"fake": func(_ string, settings *config.SiteConfigStruct, _ *config.ConfigStruct, _ *transport.Pool, _ transport.Options) (site.Site, error) {
			return &blockingBatchSite{settings: settings, keepBlocking: mode == "force"}, nil
		},
	})
	t.Cleanup(func() { session.Close() })
	shutdown := false
	command := newBatchdlCommand(session, suggest.New(session.Config, session.Clients), func() { shutdown = true })
	command.SetArgs([]string{"fixture"})
	var report strings.Builder
	command.SetErr(&report)
	if err := command.ExecuteContext(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(report.String(), "Done.") {
		t.Fatalf("batch did not write its summary: %q", &report)
	}
	fmt.Printf("shutdown=%t\n", shutdown)
}

type blockingBatchSite struct {
	site.Site
	settings     *config.SiteConfigStruct
	keepBlocking bool
}

func (s *blockingBatchSite) GetSiteConfig() *config.SiteConfigStruct { return s.settings }

func (s *blockingBatchSite) GetAllTorrents(ctx context.Context, _ string, _ bool, _ string, _ string) ([]*site.Torrent, string, error) {
	fmt.Println("ready")
	<-ctx.Done()
	if s.keepBlocking {
		fmt.Println("canceled")
		time.Sleep(time.Minute)
	}
	return nil, "", ctx.Err()
}
