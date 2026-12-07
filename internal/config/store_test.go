package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStoreRejectsReadOnlyConfigUpdate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ptool.toml")
	const original = "[[sites]]\nname='fixture'\ntype='nexusphp'\ncookie='old'\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0444); err != nil {
		t.Fatal(err)
	}
	if file, err := os.OpenFile(path, os.O_WRONLY, 0); err == nil {
		file.Close()
		t.Skip("this process can write to the read-only fixture")
	} else if !errors.Is(err, os.ErrPermission) {
		t.Fatal(err)
	}
	store := NewStore(path)
	if err := store.Load(); err != nil {
		t.Fatal(err)
	}
	update := *store.GetSiteConfig("fixture")
	update.Cookie = "new"
	if _, err := store.UpdateSites([]*SiteConfigStruct{&update}); !errors.Is(err, os.ErrPermission) {
		t.Fatalf("expected a permission error, got %v", err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || string(contents) != original || store.GetSiteConfig("fixture").Cookie != "old" {
		t.Fatalf("failed update changed the file or snapshot: %v", err)
	}
}

func TestStoreCreatesConfigAtRelativePath(t *testing.T) {
	t.Chdir(t.TempDir())
	store := NewStore("ptool.toml")
	update := &SiteConfigStruct{Name: "fixture", Type: "nexusphp", Cookie: "new"}
	if _, err := store.UpdateSites([]*SiteConfigStruct{update}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetPath("ptool.toml"); err != nil {
		t.Fatal(err)
	}
	reopened := NewStore(store.Path())
	if err := reopened.Load(); err != nil {
		t.Fatal(err)
	}
	if site := reopened.GetSiteConfig("fixture"); site == nil || site.Cookie != "new" {
		t.Fatal("site was not written to the new config")
	}
}

func TestStoreUpdatesLegacyFormats(t *testing.T) {
	for _, fixture := range []struct {
		format string
		body   string
	}{
		{"toml", `extensionKey = "keep me"
brushEnableStats = true
[[clients]]
name = "local"
type = "qbittorrent"
[[sites]]
name = "local-site"
type = "nexusphp"
cookie = "old"
[[groups]]
name = "daily"
sites = ["local-site"]
`},
		{"yaml", `extensionKey: keep me
brushEnableStats: true
clients:
  - name: local
    type: qbittorrent
sites:
  - name: local-site
    type: nexusphp
    cookie: old
groups:
  - name: daily
    sites: [local-site]
`},
	} {
		t.Run(fixture.format, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "selected."+fixture.format)
			if err := os.WriteFile(path, []byte(fixture.body), 0600); err != nil {
				t.Fatal(err)
			}
			store := NewStore(path)
			if err := store.Load(); err != nil {
				t.Fatal(err)
			}
			if !store.Get().BrushEnableStats || store.GetClientConfig("local") == nil || len(store.GetGroupSites("daily")) != 1 {
				t.Fatal("legacy config did not load")
			}
			next := *store.GetSiteConfig("local-site")
			next.Cookie = "new"
			if _, err := store.UpdateSites([]*SiteConfigStruct{&next}); err != nil {
				t.Fatal(err)
			}
			serialized, err := os.ReadFile(path)
			if err != nil || !strings.Contains(string(serialized), "keep me") {
				t.Fatalf("unrelated setting lost, err=%v\n%s", err, serialized)
			}
			reopened := NewStore(path)
			if err := reopened.Load(); err != nil {
				t.Fatal(err)
			}
			if reopened.GetSiteConfig("local-site").Cookie != "new" || reopened.GetClientConfig("local") == nil {
				t.Fatal("new cookie or previous client did not survive reload")
			}

			invalid := next
			invalid.DynamicSeedingSize = "bad size"
			if _, err := store.UpdateSites([]*SiteConfigStruct{&invalid}); err == nil {
				t.Fatal("invalid update was accepted")
			}
			after, err := os.ReadFile(path)
			if err != nil || string(after) != string(serialized) || store.GetSiteConfig("local-site").Cookie != "new" {
				t.Fatalf("failed validation changed the file or snapshot: %v", err)
			}
		})
	}
}

func TestStoreMergesSeparateSiteUpdates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "selected.toml")
	if err := os.WriteFile(path, []byte("[[sites]]\nname='one'\ntype='nexusphp'\n[[sites]]\nname='two'\ntype='nexusphp'\n"), 0600); err != nil {
		t.Fatal(err)
	}
	first, second := NewStore(path), NewStore(path)
	for _, store := range []*Store{first, second} {
		if err := store.Load(); err != nil {
			t.Fatal(err)
		}
	}
	one, two := *first.GetSiteConfig("one"), *second.GetSiteConfig("two")
	one.Cookie, two.Cookie = "new one", "new two"
	if _, err := first.UpdateSites([]*SiteConfigStruct{&one}); err != nil {
		t.Fatal(err)
	}
	if _, err := second.UpdateSites([]*SiteConfigStruct{&two}); err != nil {
		t.Fatal(err)
	}
	if second.GetSiteConfig("one").Cookie != one.Cookie || second.GetSiteConfig("two").Cookie != two.Cookie {
		t.Fatal("write did not merge the other site's update")
	}
	two.Cookie = "stale"
	if _, err := first.UpdateSites([]*SiteConfigStruct{&two}); err == nil {
		t.Fatal("stale write overwrote a newer cookie")
	}
}

func TestStoreRejectsDanglingSymlinkUpdate(t *testing.T) {
	dir := t.TempDir()
	missingTarget := filepath.Join(dir, "missing.toml")
	linkPath := filepath.Join(dir, "ptool.toml")
	if err := os.Symlink(missingTarget, linkPath); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	store := NewStore(linkPath)
	update := &SiteConfigStruct{Name: "fixture", Type: "nexusphp", Cookie: "new"}
	if _, err := store.UpdateSites([]*SiteConfigStruct{update}); err == nil {
		t.Fatal("expected error when updating a dangling symlink")
	}
	info, err := os.Lstat(linkPath)
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("dangling symlink was replaced or removed: info=%v err=%v", info, err)
	}
}
