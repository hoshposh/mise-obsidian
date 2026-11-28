package vaultsync

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hoshposh/mise-obsidian/cli/internal/mise"
)

// dropTools rewrites mise.toml to declare only keep (and locks them).
func (e *testEnv) dropTools(keep ...string) {
	e.t.Helper()
	var toml, lock strings.Builder
	toml.WriteString("[tools]\n")
	for _, tool := range keep {
		fmt.Fprintf(&toml, "%q = \"latest\"\n", tool)
		fmt.Fprintf(&lock, "[[tools.%q]]\nversion = \"1\"\n\n", tool)
	}
	writeFile(e.t, filepath.Join(e.root, "mise.toml"), toml.String())
	writeFile(e.t, filepath.Join(e.root, "mise.lock"), lock.String())
}

func TestRemoveDropped(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", true)
	e.mustSync()
	writeFile(t, e.pluginFile("dataview", "data.json"), `{"user":"settings"}`)
	e.dropTools()

	res := e.mustSync()
	if want := []string{"- dataview"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
	if len(res.Warnings) != 0 || !res.Changed || res.Failed {
		t.Fatalf("unexpected result %+v", res)
	}
	for _, f := range []string{"main.js", "manifest.json", "styles.css"} {
		if exists(e.pluginFile("dataview", f)) {
			t.Fatalf("%s not removed", f)
		}
	}
	if readFile(t, e.pluginFile("dataview", "data.json")) != `{"user":"settings"}` {
		t.Fatal("data.json was touched")
	}
	if got := e.enabled(); len(got) != 0 {
		t.Fatalf("enabled = %v", got)
	}
	if _, ok := e.record().Plugins["dataview"]; ok {
		t.Fatal("still in record")
	}
}

func TestRemoveDeletesEmptyFolder(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	e.dropTools()
	res := e.mustSync()
	if want := []string{"- dataview"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q", res.Lines)
	}
	if exists(filepath.Join(e.root, ".obsidian", "plugins", "dataview")) {
		t.Fatal("empty plugin folder kept")
	}
}

func TestRemoveChangedFilesWarns(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	writeFile(t, e.pluginFile("dataview", "main.js"), "hand edited")
	e.dropTools()
	res := e.mustSync()
	if want := []string{"- dataview"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q", res.Lines)
	}
	if want := []string{"! dataview: files changed outside mise; removed anyway"}; !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if exists(e.pluginFile("dataview", "main.js")) {
		t.Fatal("main.js not removed")
	}
}

func TestRemoveSkipsMissingFilesAndKeepsOtherFiles(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	if err := os.Remove(e.pluginFile("dataview", "main.js")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, e.pluginFile("dataview", "notes.txt"), "mine")
	e.dropTools()
	res := e.mustSync()
	if len(res.Warnings) != 0 || res.Failed || !reflect.DeepEqual(res.Lines, []string{"- dataview"}) {
		t.Fatalf("unexpected result %+v", res)
	}
	if readFile(t, e.pluginFile("dataview", "notes.txt")) != "mine" {
		t.Fatal("unrecorded file touched")
	}
}

func TestRemoveOnlyDeletesReleaseFiles(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	// A tampered record must not make sync delete user data.
	rec := e.record()
	entry := rec.Plugins["dataview"]
	entry.Files["data.json"] = "sha256:00"
	rec.Plugins["dataview"] = entry
	v := e.vault()
	if err := v.SaveRecord(rec); err != nil {
		t.Fatal(err)
	}
	writeFile(t, e.pluginFile("dataview", "data.json"), "precious")
	e.dropTools()
	e.mustSync()
	if readFile(t, e.pluginFile("dataview", "data.json")) != "precious" {
		t.Fatal("data.json deleted")
	}
}

func TestRemoveRejectsUnsafeRecordID(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	outside := filepath.Join(e.root, "main.js")
	writeFile(t, outside, "vault note")
	rec := e.record()
	rec.Plugins["../.."] = rec.Plugins["dataview"]
	if err := e.vault().SaveRecord(rec); err != nil {
		t.Fatal(err)
	}
	e.dropTools()
	res := e.mustSync()
	if readFile(t, outside) != "vault note" {
		t.Fatal("deleted a file outside the plugin folder")
	}
	if !res.Failed {
		t.Fatalf("expected Failed, got %+v", res)
	}
	if _, ok := e.record().Plugins["../.."]; !ok {
		t.Fatal("unsafe record entry should be left for the user")
	}
}

func TestRemoveKeepsPluginRedeclaredUnderOtherKey(t *testing.T) {
	keyA, keyB := "obsidian:dataview", "obsidian:github:blacksmithgu/obsidian-dataview"
	e := newEnv(t, keyA)
	e.install(keyA, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	e.dropTools(keyB)
	e.run.tools = map[string][]mise.ToolEntry{keyB: e.run.tools[keyA]}
	res := e.mustSync()
	if len(res.Lines) != 0 || len(res.Warnings) != 0 {
		t.Fatalf("unexpected result %+v", res)
	}
	if !exists(e.pluginFile("dataview", "main.js")) {
		t.Fatal("plugin removed although still declared")
	}
}

func TestRemoveUsesLocalConfigToo(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	// Moved to mise.local.toml: still declared, so not removed.
	e.dropTools()
	writeFile(t, filepath.Join(e.root, "mise.local.toml"), fmt.Sprintf("[tools]\n%q = \"latest\"\n", dv))
	e.run.tools[dv][0].Source.Path = filepath.Join(e.root, "mise.local.toml")
	res := e.mustSync()
	if len(res.Lines) != 0 || !exists(e.pluginFile("dataview", "main.js")) {
		t.Fatalf("unexpected removal: %+v", res)
	}
}

func TestUnresolvedToolBlocksRemovals(t *testing.T) {
	a, b, c := "obsidian:aaa", "obsidian:bbb", "obsidian:ccc"
	e := newEnv(t, a, b)
	e.install(a, "aaa", "aaa", "1.0.0", false)
	e.install(b, "bbb", "bbb", "1.0.0", false)
	e.mustSync()
	// B is dropped from config; A is declared but mise returns nothing for it.
	// C is a new tool that does resolve.
	e.dropTools(a, c)
	e.install(c, "ccc", "ccc", "1.0.0", false)
	delete(e.run.tools, a)
	res := e.mustSync()
	if want := []string{"! mise could not resolve " + a + "; skipping removals this run"}; !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if want := []string{"+ ccc 1.0.0"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
	if !exists(e.pluginFile("bbb", "main.js")) {
		t.Fatal("bbb removed despite unresolved tool")
	}
	if _, ok := e.record().Plugins["bbb"]; !ok {
		t.Fatal("bbb dropped from record")
	}
}

func TestNotInstalledToolBlocksRemovals(t *testing.T) {
	a, b := "obsidian:aaa", "obsidian:bbb"
	e := newEnv(t, a, b)
	e.install(a, "aaa", "aaa", "1.0.0", false)
	e.install(b, "bbb", "bbb", "1.0.0", false)
	e.mustSync()
	e.dropTools(a)
	e.run.tools[a][0].Installed = false
	res := e.mustSync()
	if len(res.Lines) != 0 || res.Changed {
		t.Fatalf("unexpected result %+v", res)
	}
	want := []string{
		"! " + a + ": not installed — run mise install",
		"! skipping removals this run until all declared plugins are installed",
	}
	if !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if !exists(e.pluginFile("bbb", "main.js")) {
		t.Fatal("bbb removed despite not-installed tool")
	}
	if _, ok := e.record().Plugins["bbb"]; !ok {
		t.Fatal("bbb dropped from record")
	}
}

func TestSwitchToNotInstalledKeyKeepsOldFiles(t *testing.T) {
	keyA, keyB := "obsidian:dataview", "obsidian:github:blacksmithgu/obsidian-dataview"
	e := newEnv(t, keyA)
	e.install(keyA, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	e.dropTools(keyB)
	e.run.tools = map[string][]mise.ToolEntry{keyB: e.run.tools[keyA]}
	e.run.tools[keyB][0].Installed = false
	res := e.mustSync()
	if len(res.Lines) != 0 || res.Changed {
		t.Fatalf("unexpected result %+v", res)
	}
	if len(res.Warnings) != 2 ||
		res.Warnings[0] != "! "+keyB+": not installed — run mise install" ||
		res.Warnings[1] != "! skipping removals this run until all declared plugins are installed" {
		t.Fatalf("Warnings = %q", res.Warnings)
	}
	if !exists(e.pluginFile("dataview", "main.js")) || !exists(e.pluginFile("dataview", "manifest.json")) {
		t.Fatal("old plugin files removed")
	}
	if got := e.enabled(); !reflect.DeepEqual(got, []string{"dataview"}) {
		t.Fatalf("enabled = %v", got)
	}
	if _, ok := e.record().Plugins["dataview"]; !ok {
		t.Fatal("record entry dropped")
	}
}

func TestUnresolvedAndNotInstalledGiveNoExtraWarning(t *testing.T) {
	a, b, c := "obsidian:aaa", "obsidian:bbb", "obsidian:ccc"
	e := newEnv(t, a, b, c)
	e.install(a, "aaa", "aaa", "1.0.0", false)
	e.install(b, "bbb", "bbb", "1.0.0", false)
	e.install(c, "ccc", "ccc", "1.0.0", false)
	e.mustSync()
	e.dropTools(a, b)
	delete(e.run.tools, a)
	e.run.tools[b][0].Installed = false
	res := e.mustSync()
	want := []string{
		"! mise could not resolve " + a + "; skipping removals this run",
		"! " + b + ": not installed — run mise install",
	}
	if !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if !exists(e.pluginFile("ccc", "main.js")) {
		t.Fatal("ccc removed")
	}
}

func TestRemovalsSortedAfterInstalls(t *testing.T) {
	e := newEnv(t, "obsidian:old-b", "obsidian:old-a")
	e.install("obsidian:old-b", "old-b", "old-b", "1.0.0", false)
	e.install("obsidian:old-a", "old-a", "old-a", "1.0.0", false)
	e.mustSync()
	e.dropTools(dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	res := e.mustSync()
	if want := []string{"+ dataview 0.5.70", "- old-a", "- old-b"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
}

func TestDryRunRemovalWritesNothing(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	writeFile(t, e.pluginFile("dataview", "main.js"), "hand edited")
	e.dropTools()
	before := snapshotTree(t, e.root)
	res, err := Run(context.Background(), e.run, Options{Vault: e.root, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"- dataview", "(dry run: no files changed)"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
	if want := []string{"! dataview: files changed outside mise; removed anyway"}; !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q", res.Warnings)
	}
	if !res.Changed {
		t.Fatal("Changed = false")
	}
	if after := snapshotTree(t, e.root); !reflect.DeepEqual(before, after) {
		t.Fatal("vault changed during dry run")
	}
}

func TestSwitchToUnidentifiableKeyKeepsOldFiles(t *testing.T) {
	keyA, keyB := "obsidian:dataview", "obsidian:github:blacksmithgu/obsidian-dataview"
	e := newEnv(t, keyA)
	e.install(keyA, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	e.dropTools(keyB)
	dir := e.install(keyB, "dataview-b", "dataview", "0.5.70", false)
	delete(e.run.tools, keyA)
	writeFile(t, filepath.Join(dir, "manifest.json"), `{"version":"0.5.68"}`)
	res := e.mustSync()
	if !res.Failed || res.Changed || len(res.Lines) != 0 {
		t.Fatalf("unexpected result %+v", res)
	}
	if len(res.Warnings) != 2 || !strings.HasPrefix(res.Warnings[0], "! "+keyB+": ") ||
		res.Warnings[1] != "! skipping removals this run until all declared plugins are installed" {
		t.Fatalf("Warnings = %q", res.Warnings)
	}
	if !exists(e.pluginFile("dataview", "main.js")) || !exists(e.pluginFile("dataview", "manifest.json")) {
		t.Fatal("old plugin files removed")
	}
	if _, ok := e.record().Plugins["dataview"]; !ok {
		t.Fatal("record entry dropped")
	}
}

func TestRemoveIgnoresRecordEntriesFromOtherBackend(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	// A mistyped --backend declares nothing; it must not remove plugins
	// recorded under the real backend.
	res, err := Run(context.Background(), e.run, Options{Vault: e.root, Backend: "obsidain"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Lines) != 0 || res.Changed {
		t.Fatalf("unexpected result %+v", res)
	}
	if !exists(e.pluginFile("dataview", "main.js")) {
		t.Fatal("plugin removed by a sync for another backend")
	}
	if got := e.enabled(); !reflect.DeepEqual(got, []string{"dataview"}) {
		t.Fatalf("enabled = %v", got)
	}
}

func TestUnreadConfigInVaultBlocksRemovals(t *testing.T) {
	a, b, c := "obsidian:aaa", "obsidian:bbb", "obsidian:ccc"
	e := newEnv(t, a, b)
	e.install(a, "aaa", "aaa", "1.0.0", false)
	e.install(b, "bbb", "bbb", "1.0.0", false)
	e.mustSync()
	// B moved out of mise.toml into .config/mise.toml, which mise reads but
	// obsidian-mise does not: B must not be removed.
	e.dropTools(a)
	unread := filepath.Join(e.root, ".config", "mise.toml")
	writeFile(t, unread, fmt.Sprintf("[tools]\n%q = \"latest\"\n", b))
	e.run.tools[b][0].Source.Path = unread
	// A tool from a config outside the vault (e.g. global) is not a concern.
	e.install(c, "ccc", "ccc", "1.0.0", false)
	e.run.tools[c][0].Source.Path = filepath.Join(t.TempDir(), "config.toml")
	res := e.mustSync()
	want := []string{"! " + b + " is declared in " + filepath.Join(".config", "mise.toml") +
		", which obsidian-mise does not read; skipping removals this run"}
	if !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if len(res.Lines) != 0 || res.Changed {
		t.Fatalf("unexpected result %+v", res)
	}
	if !exists(e.pluginFile("bbb", "main.js")) {
		t.Fatal("bbb removed although declared in an unread config")
	}
	if _, ok := e.record().Plugins["bbb"]; !ok {
		t.Fatal("bbb dropped from record")
	}
}

func TestUnreadConfigCheckFollowsSymlinks(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(e.root, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	// mise reports the vault's own mise.toml through a symlinked path.
	e.run.tools[dv][0].Source.Path = filepath.Join(link, "mise.toml")
	res := e.mustSync()
	if len(res.Warnings) != 0 {
		t.Fatalf("Warnings = %q, want none", res.Warnings)
	}
}

func TestRemoveRejectsEmptyRecordID(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	// An empty id names the plugins folder itself.
	stray := filepath.Join(e.root, ".obsidian", "plugins", "main.js")
	writeFile(t, stray, "not a plugin")
	rec := e.record()
	rec.Plugins[""] = rec.Plugins["dataview"]
	if err := e.vault().SaveRecord(rec); err != nil {
		t.Fatal(err)
	}
	e.dropTools()
	res := e.mustSync()
	if readFile(t, stray) != "not a plugin" {
		t.Fatal("deleted a file in the plugins folder itself")
	}
	if !res.Failed {
		t.Fatalf("expected Failed, got %+v", res)
	}
	if _, ok := e.record().Plugins[""]; !ok {
		t.Fatal("empty-id record entry should be left for the user")
	}
}
