package vaultsync

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/hoshposh/mise-obsidian/cli/internal/vault"
)

// linkPlugin makes .obsidian/plugins/<id> a symlink to a new directory outside
// the vault holding a plugin's development files, and returns that directory.
// It skips the test when symlinks are unavailable.
func (e *testEnv) linkPlugin(id string) string {
	e.t.Helper()
	target := e.t.TempDir()
	writeFile(e.t, filepath.Join(target, "main.js"), "dev main "+id)
	writeFile(e.t, filepath.Join(target, "manifest.json"), fmt.Sprintf(`{"id":%q,"version":"9.9.9-dev"}`, id))
	writeFile(e.t, filepath.Join(target, "data.json"), `{"dev":"settings"}`)
	plugins := filepath.Join(e.root, ".obsidian", "plugins")
	if err := os.MkdirAll(plugins, 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(plugins, id)); err != nil {
		e.t.Skipf("symlinks unavailable: %v", err)
	}
	return target
}

// recordLinked writes a record entry for id whose hashes match the files in
// target, as a sync that wrote through the link would have left it.
func (e *testEnv) recordLinked(id, tool, version, target string) {
	e.t.Helper()
	files := map[string]string{}
	for _, name := range []string{"main.js", "manifest.json"} {
		h, err := vault.HashFile(filepath.Join(target, name))
		if err != nil {
			e.t.Fatal(err)
		}
		files[name] = h
	}
	v := e.vault()
	rec, err := v.LoadRecord()
	if err != nil {
		e.t.Fatal(err)
	}
	rec.Plugins[id] = vault.RecordEntry{Tool: tool, Version: version, Files: files}
	if err := v.SaveRecord(rec); err != nil {
		e.t.Fatal(err)
	}
}

func (e *testEnv) setEnabled(ids ...string) {
	e.t.Helper()
	if err := e.vault().SaveEnabled(ids); err != nil {
		e.t.Fatal(err)
	}
}

func skipWarning(id, target string) string {
	return fmt.Sprintf("! %s: .obsidian/plugins/%s is a symlink to %s; not touching it (remove the link to let mise manage it)", id, id, target)
}

func keepWarning(id, target string) string {
	return fmt.Sprintf("! %s: .obsidian/plugins/%s is a symlink to %s; not removing it (remove the link yourself)", id, id, target)
}

func assertSameTree(t *testing.T, what string, before, after map[string]string) {
	t.Helper()
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("%s changed:\nbefore %v\nafter  %v", what, before, after)
	}
}

func assertStillLinked(t *testing.T, e *testEnv, id string) {
	t.Helper()
	info, err := os.Lstat(filepath.Join(e.root, ".obsidian", "plugins", id))
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("plugin folder is no longer a symlink (err = %v)", err)
	}
}

func TestSymlinkedPluginFolderUntouched(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", true)
	target := e.linkPlugin("dataview")
	e.setEnabled("calendar")
	before := snapshotTree(t, target)

	res := e.mustSync()
	if want := []string{skipWarning("dataview", target)}; !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if len(res.Lines) != 0 || res.Changed || res.Failed {
		t.Fatalf("unexpected result %+v", res)
	}
	assertSameTree(t, "link target", before, snapshotTree(t, target))
	assertStillLinked(t, e, "dataview")
	if _, ok := e.record().Plugins["dataview"]; ok {
		t.Fatal("linked plugin recorded as managed")
	}
	if got := e.enabled(); !reflect.DeepEqual(got, []string{"calendar"}) {
		t.Fatalf("enabled = %v", got)
	}
}

func TestSymlinkedRecordedPluginIsForgotten(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", true)
	target := e.linkPlugin("dataview")
	// The incident's state: an earlier sync wrote through the link and recorded it.
	e.recordLinked("dataview", dv, "0.5.68", target)
	e.setEnabled("dataview")
	before := snapshotTree(t, target)

	res := e.mustSync()
	if want := []string{skipWarning("dataview", target)}; !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if len(res.Lines) != 0 || res.Changed || res.Failed {
		t.Fatalf("unexpected result %+v", res)
	}
	assertSameTree(t, "link target", before, snapshotTree(t, target))
	assertStillLinked(t, e, "dataview")
	if _, ok := e.record().Plugins["dataview"]; ok {
		t.Fatal("record entry for linked plugin kept")
	}
	if got := e.enabled(); !reflect.DeepEqual(got, []string{"dataview"}) {
		t.Fatalf("enabled = %v", got)
	}
}

func TestSymlinkedDroppedPluginNotRemoved(t *testing.T) {
	e := newEnv(t, dv)
	target := e.linkPlugin("dataview")
	e.recordLinked("dataview", dv, "0.5.70", target)
	e.setEnabled("dataview")
	e.dropTools()
	before := snapshotTree(t, target)

	res := e.mustSync()
	if want := []string{keepWarning("dataview", target)}; !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if len(res.Lines) != 0 || res.Changed || res.Failed {
		t.Fatalf("unexpected result %+v", res)
	}
	assertSameTree(t, "link target", before, snapshotTree(t, target))
	assertStillLinked(t, e, "dataview")
	if _, ok := e.record().Plugins["dataview"]; ok {
		t.Fatal("record entry for linked plugin kept")
	}
	if got := e.enabled(); !reflect.DeepEqual(got, []string{"dataview"}) {
		t.Fatalf("enabled = %v", got)
	}
}

func TestSymlinkedPluginFolderDryRun(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", true)
	target := e.linkPlugin("dataview")
	e.setEnabled("calendar")
	beforeVault, beforeTarget := snapshotTree(t, e.root), snapshotTree(t, target)

	res, err := Run(context.Background(), e.run, Options{Vault: e.root, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{skipWarning("dataview", target)}; !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if want := []string{"(dry run: no files changed)"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
	if res.Changed || res.Failed {
		t.Fatalf("unexpected result %+v", res)
	}
	assertSameTree(t, "vault", beforeVault, snapshotTree(t, e.root))
	assertSameTree(t, "link target", beforeTarget, snapshotTree(t, target))
	if exists(filepath.Join(e.root, ".obsidian", "mise-managed.json")) {
		t.Fatal("dry run wrote mise-managed.json")
	}
}

func TestSymlinkedDryRunKeepsRecord(t *testing.T) {
	for _, drop := range []bool{false, true} {
		t.Run(fmt.Sprintf("dropped=%v", drop), func(t *testing.T) {
			e := newEnv(t, dv)
			e.install(dv, "dataview", "dataview", "0.5.70", true)
			target := e.linkPlugin("dataview")
			e.recordLinked("dataview", dv, "0.5.68", target)
			want := skipWarning("dataview", target)
			if drop {
				e.dropTools()
				want = keepWarning("dataview", target)
			}
			beforeVault, beforeTarget := snapshotTree(t, e.root), snapshotTree(t, target)

			res, err := Run(context.Background(), e.run, Options{Vault: e.root, DryRun: true})
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(res.Warnings, []string{want}) {
				t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
			}
			assertSameTree(t, "vault", beforeVault, snapshotTree(t, e.root))
			assertSameTree(t, "link target", beforeTarget, snapshotTree(t, target))
		})
	}
}

func TestSymlinkRemovedThenFreshInstall(t *testing.T) {
	e := newEnv(t, dv)
	src := e.install(dv, "dataview", "dataview", "0.5.70", true)
	target := e.linkPlugin("dataview")
	e.recordLinked("dataview", dv, "0.5.68", target)
	before := snapshotTree(t, target)
	e.mustSync()

	// The user removes the link.
	if err := os.Remove(filepath.Join(e.root, ".obsidian", "plugins", "dataview")); err != nil {
		t.Fatal(err)
	}
	res := e.mustSync()
	if want := []string{"+ dataview 0.5.70"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
	if len(res.Warnings) != 0 || res.Failed {
		t.Fatalf("unexpected result %+v", res)
	}
	info, err := os.Lstat(filepath.Join(e.root, ".obsidian", "plugins", "dataview"))
	if err != nil || !info.IsDir() {
		t.Fatalf("plugin folder not a real directory: %v, %v", info, err)
	}
	for _, f := range vault.ReleaseFiles {
		if readFile(t, e.pluginFile("dataview", f)) != readFile(t, filepath.Join(src, f)) {
			t.Fatalf("%s not copied", f)
		}
	}
	if entry, ok := e.record().Plugins["dataview"]; !ok || entry.Version != "0.5.70" {
		t.Fatalf("bad record entry %+v", entry)
	}
	assertSameTree(t, "link target", before, snapshotTree(t, target))
}
