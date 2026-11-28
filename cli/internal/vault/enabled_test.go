package vault

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func newTestVault(t *testing.T) *Vault {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".obsidian"), 0o755); err != nil {
		t.Fatal(err)
	}
	v, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestLoadEnabledMissing(t *testing.T) {
	v := newTestVault(t)
	got, err := v.LoadEnabled()
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("want empty non-nil slice, got %#v", got)
	}
}

func TestEnabledRoundTripPreservesOrder(t *testing.T) {
	v := newTestVault(t)
	if err := v.SaveEnabled([]string{"b", "a"}); err != nil {
		t.Fatal(err)
	}
	got, err := v.LoadEnabled()
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"b", "a"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	b, err := os.ReadFile(filepath.Join(v.Root, ".obsidian", "community-plugins.json"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "[\n  \"b\",\n  \"a\"\n]\n"; string(b) != want {
		t.Fatalf("file = %q, want %q", b, want)
	}
}

func TestSaveEnabledEmpty(t *testing.T) {
	v := newTestVault(t)
	if err := v.SaveEnabled(nil); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(v.Root, ".obsidian", "community-plugins.json"))
	if strings.TrimSpace(string(b)) != "[]" {
		t.Fatalf("file = %q, want []", b)
	}
}

func TestLoadEnabledConflictMarkers(t *testing.T) {
	v := newTestVault(t)
	path := filepath.Join(v.Root, ".obsidian", "community-plugins.json")
	content := "<<<<<<< HEAD\n[\"a\"]\n=======\n[\"b\"]\n>>>>>>> other\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := v.LoadEnabled()
	if err == nil || !strings.Contains(err.Error(), "community-plugins.json") {
		t.Fatalf("want error naming community-plugins.json, got %v", err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != content {
		t.Fatalf("file modified: %q", b)
	}
}
