package vault

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenRejectsNonVault(t *testing.T) {
	dir := t.TempDir()
	_, err := Open(dir)
	if !errors.Is(err, ErrNotVault) {
		t.Fatalf("want ErrNotVault, got %v", err)
	}
}

func TestPluginLink(t *testing.T) {
	root := t.TempDir()
	plugins := filepath.Join(root, ".obsidian", "plugins")
	if err := os.MkdirAll(filepath.Join(plugins, "real"), 0o755); err != nil {
		t.Fatal(err)
	}
	external := t.TempDir()
	if err := os.Symlink(external, filepath.Join(plugins, "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	v, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}

	target, linked, err := v.PluginLink("linked")
	if err != nil || !linked || target != external {
		t.Fatalf("linked: got (%q, %v, %v), want (%q, true, nil)", target, linked, err, external)
	}
	for _, id := range []string{"real", "missing"} {
		target, linked, err := v.PluginLink(id)
		if err != nil || linked || target != "" {
			t.Fatalf("%s: got (%q, %v, %v), want (\"\", false, nil)", id, target, linked, err)
		}
	}
}

func TestOpenResolvesSymlink(t *testing.T) {
	real := t.TempDir()
	if err := os.Mkdir(filepath.Join(real, ".obsidian"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	v, err := Open(link)
	if err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	if v.Root != want {
		t.Fatalf("Root = %q, want %q", v.Root, want)
	}
	wantDir := filepath.Join(want, ".obsidian", "plugins", "dataview")
	if got := v.PluginDir("dataview"); got != wantDir {
		t.Fatalf("PluginDir = %q, want %q", got, wantDir)
	}
}
