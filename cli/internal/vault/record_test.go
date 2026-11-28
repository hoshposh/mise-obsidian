package vault

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestRecordRoundTrip(t *testing.T) {
	v := newTestVault(t)
	r := Record{Version: 1, Plugins: map[string]RecordEntry{
		"dataview": {
			Tool:    "obsidian:dataview",
			Version: "0.5.70",
			Files:   map[string]string{"main.js": "sha256:x"},
		},
	}}
	if err := v.SaveRecord(r); err != nil {
		t.Fatal(err)
	}
	got, err := v.LoadRecord()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, r) {
		t.Fatalf("got %#v want %#v", got, r)
	}
	b, _ := os.ReadFile(filepath.Join(v.Root, ".obsidian", "mise-managed.json"))
	if !strings.Contains(string(b), "\n  \"version\": 1,") {
		t.Fatalf("not 2-space indented: %q", b)
	}
}

func TestLoadRecordMissing(t *testing.T) {
	v := newTestVault(t)
	got, err := v.LoadRecord()
	if err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || got.Plugins == nil || len(got.Plugins) != 0 {
		t.Fatalf("got %#v", got)
	}
}

func TestLoadRecordNullPlugins(t *testing.T) {
	v := newTestVault(t)
	path := filepath.Join(v.Root, ".obsidian", "mise-managed.json")
	for _, content := range []string{`{"version":1,"plugins":null}`, `{"version":1}`} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		got, err := v.LoadRecord()
		if err != nil {
			t.Fatal(err)
		}
		if got.Plugins == nil || len(got.Plugins) != 0 {
			t.Fatalf("%s: got %#v", content, got)
		}
	}
}

func TestLoadRecordConflictMarkers(t *testing.T) {
	v := newTestVault(t)
	path := filepath.Join(v.Root, ".obsidian", "mise-managed.json")
	content := "<<<<<<< HEAD\n{\"version\":1}\n=======\n{}\n>>>>>>> other\n"
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := v.LoadRecord()
	if err == nil || !strings.Contains(err.Error(), "mise-managed.json") {
		t.Fatalf("want error naming mise-managed.json, got %v", err)
	}
	b, _ := os.ReadFile(path)
	if string(b) != content {
		t.Fatalf("file modified: %q", b)
	}
}

func TestLoadRecordWrongVersion(t *testing.T) {
	v := newTestVault(t)
	path := filepath.Join(v.Root, ".obsidian", "mise-managed.json")
	if err := os.WriteFile(path, []byte(`{"version":2,"plugins":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := v.LoadRecord()
	if err == nil || !strings.Contains(err.Error(), "mise-managed.json") {
		t.Fatalf("want error naming mise-managed.json, got %v", err)
	}
}
