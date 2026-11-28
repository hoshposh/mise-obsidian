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
