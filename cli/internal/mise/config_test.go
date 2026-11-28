package mise

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDeclaredToolsFiltersBackend(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "mise.toml"), `[tools]
go = "1.26"
"obsidian:dataview" = "latest"
"obsidian:github:TfTHacker/obsidian42-brat" = { version = "latest", prerelease = true }
`)
	got, err := DeclaredTools(dir, "obsidian")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{
		"obsidian:dataview":                         true,
		"obsidian:github:TfTHacker/obsidian42-brat": true,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDeclaredToolsMergesLocalFile(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "mise.toml"), "[tools]\n\"obsidian:dataview\" = \"latest\"\n")
	writeFile(t, filepath.Join(dir, "mise.local.toml"), "[tools]\n\"obsidian:templater-obsidian\" = \"latest\"\n")
	got, err := DeclaredTools(dir, "obsidian")
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"obsidian:dataview": true, "obsidian:templater-obsidian": true}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDeclaredToolsIgnoresParentDir(t *testing.T) {
	parent := t.TempDir()
	writeFile(t, filepath.Join(parent, "mise.toml"), "[tools]\n\"obsidian:x\" = \"latest\"\n")
	vault := filepath.Join(parent, "vault")
	if err := os.Mkdir(vault, 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := DeclaredTools(vault, "obsidian")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %v, want empty", got)
	}
}

func TestDeclaredToolsBadTOML(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "mise.toml"), "[tools\nbroken")
	_, err := DeclaredTools(dir, "obsidian")
	if err == nil || !strings.Contains(err.Error(), "mise.toml") {
		t.Fatalf("err = %v, want it to name mise.toml", err)
	}
}

func TestDeclaredToolsNoToolsTable(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, ".mise.toml"), "[env]\nFOO = \"bar\"\n")
	got, err := DeclaredTools(dir, "obsidian")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %v, want empty", got)
	}
}

func TestConfigFilesEachOnceSorted(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"mise.toml", ".mise.toml", "mise.local.toml", ".mise.local.toml", "mise.dev.toml", ".mise.dev.toml", "other.toml", "mise.lock"} {
		writeFile(t, filepath.Join(dir, n), "")
	}
	// A directory matching the pattern is not a config file.
	if err := os.Mkdir(filepath.Join(dir, "mise.dir.toml"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := ConfigFiles(dir)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, n := range []string{".mise.dev.toml", ".mise.local.toml", ".mise.toml", "mise.dev.toml", "mise.local.toml", "mise.toml"} {
		want = append(want, filepath.Join(dir, n))
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestDeclaredToolsInUsesOnlyGivenFiles(t *testing.T) {
	dir := t.TempDir()
	shared := filepath.Join(dir, "mise.toml")
	local := filepath.Join(dir, "mise.local.toml")
	writeFile(t, shared, "[tools]\ngo = \"1.26\"\n\"obsidian:dataview\" = \"latest\"\n")
	writeFile(t, local, "[tools]\n\"obsidian:calendar\" = \"latest\"\n")

	got, err := DeclaredToolsIn([]string{shared}, "obsidian")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{"obsidian:dataview": true}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	got, err = DeclaredToolsIn([]string{shared, local}, "obsidian")
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{"obsidian:dataview": true, "obsidian:calendar": true}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}

	got, err = DeclaredToolsIn(nil, "obsidian")
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v; want empty", got, err)
	}
}
