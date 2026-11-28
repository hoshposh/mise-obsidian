package mise

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLockedTools(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "mise.lock"), `lockfile_version = 4

[[tools."obsidian:github:TfTHacker/obsidian42-brat"]]
version = "2.2.0"
backend = "obsidian:github:TfTHacker/obsidian42-brat"
specifiers = ["latest"]
`)
	tools, exists, err := LockedTools(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !exists {
		t.Fatal("exists = false, want true")
	}
	want := map[string]bool{"obsidian:github:TfTHacker/obsidian42-brat": true}
	if !reflect.DeepEqual(tools, want) {
		t.Fatalf("got %v, want %v", tools, want)
	}
}

func TestLockedToolsMissing(t *testing.T) {
	tools, exists, err := LockedTools(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatal("exists = true, want false")
	}
	if len(tools) != 0 {
		t.Fatalf("got %v, want empty", tools)
	}
}

func TestLockedToolsBadTOML(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "mise.lock"), "[tools\nbroken")
	_, exists, err := LockedTools(dir)
	if err == nil || !strings.Contains(err.Error(), "mise.lock") {
		t.Fatalf("err = %v, want it to name mise.lock", err)
	}
	if !exists {
		t.Fatal("exists = false, want true (file is present)")
	}
}
