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
	"github.com/hoshposh/mise-obsidian/cli/internal/vault"
)

type fakeRunner struct {
	tools map[string][]mise.ToolEntry
}

func (f *fakeRunner) LsCurrent(ctx context.Context, dir string) (map[string][]mise.ToolEntry, error) {
	return f.tools, nil
}

type testEnv struct {
	t     *testing.T
	root  string // vault root
	store string // fake mise install store
	run   *fakeRunner
}

// newEnv creates a vault declaring (and locking) the given tools.
func newEnv(t *testing.T, tools ...string) *testEnv {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".obsidian"), 0o755); err != nil {
		t.Fatal(err)
	}
	var toml, lock strings.Builder
	toml.WriteString("[tools]\n")
	lock.WriteString("")
	for _, tool := range tools {
		fmt.Fprintf(&toml, "%q = \"latest\"\n", tool)
		fmt.Fprintf(&lock, "[[tools.%q]]\nversion = \"1\"\n\n", tool)
	}
	writeFile(t, filepath.Join(root, "mise.toml"), toml.String())
	writeFile(t, filepath.Join(root, "mise.lock"), lock.String())
	return &testEnv{t: t, root: root, store: t.TempDir(), run: &fakeRunner{tools: map[string][]mise.ToolEntry{}}}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// install registers a store dir for tool at version and returns it. The
// manifest version is deliberately stale, as real plugins ship.
func (e *testEnv) install(tool, name, id, version string, styles bool) string {
	e.t.Helper()
	dir := filepath.Join(e.store, "installs", "obsidian-"+name, version)
	writeFile(e.t, filepath.Join(dir, "main.js"), "main "+name+" "+version)
	writeFile(e.t, filepath.Join(dir, "manifest.json"), fmt.Sprintf(`{"id":%q,"version":"0.5.68"}`, id))
	if styles {
		writeFile(e.t, filepath.Join(dir, "styles.css"), "css "+name+" "+version)
	}
	e.run.tools[tool] = []mise.ToolEntry{{
		Version:     version,
		InstallPath: dir,
		Source:      mise.Source{Type: "mise.toml", Path: filepath.Join(e.root, "mise.toml")},
		Installed:   true,
		Active:      true,
	}}
	return dir
}

func (e *testEnv) sync() (Result, error) {
	e.t.Helper()
	return Run(context.Background(), e.run, Options{Vault: e.root})
}

func (e *testEnv) mustSync() Result {
	e.t.Helper()
	res, err := e.sync()
	if err != nil {
		e.t.Fatal(err)
	}
	return res
}

func (e *testEnv) pluginFile(id, name string) string {
	return filepath.Join(e.root, ".obsidian", "plugins", id, name)
}

func (e *testEnv) vault() *vault.Vault {
	e.t.Helper()
	v, err := vault.Open(e.root)
	if err != nil {
		e.t.Fatal(err)
	}
	return v
}

func (e *testEnv) enabled() []string {
	e.t.Helper()
	v, err := vault.Open(e.root)
	if err != nil {
		e.t.Fatal(err)
	}
	ids, err := v.LoadEnabled()
	if err != nil {
		e.t.Fatal(err)
	}
	return ids
}

func (e *testEnv) record() vault.Record {
	e.t.Helper()
	v, err := vault.Open(e.root)
	if err != nil {
		e.t.Fatal(err)
	}
	r, err := v.LoadRecord()
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

const dv = "obsidian:dataview"

func TestFreshInstallCopiesAndEnables(t *testing.T) {
	e := newEnv(t, dv)
	src := e.install(dv, "dataview", "dataview", "0.5.70", true)
	res := e.mustSync()
	if want := []string{"+ dataview 0.5.70"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
	if !res.Changed || res.Failed || len(res.Warnings) != 0 {
		t.Fatalf("unexpected result %+v", res)
	}
	if got := e.enabled(); !reflect.DeepEqual(got, []string{"dataview"}) {
		t.Fatalf("enabled = %v", got)
	}
	for _, f := range vault.ReleaseFiles {
		if readFile(t, e.pluginFile("dataview", f)) != readFile(t, filepath.Join(src, f)) {
			t.Fatalf("%s not copied", f)
		}
	}
	entry, ok := e.record().Plugins["dataview"]
	if !ok || entry.Version != "0.5.70" || entry.Tool != dv {
		t.Fatalf("bad record entry %+v", entry)
	}
	want, _ := vault.HashFile(filepath.Join(src, "main.js"))
	if entry.Files["main.js"] != want || len(entry.Files) != 3 {
		t.Fatalf("record files %v", entry.Files)
	}
}

func TestUnchangedIsSilent(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", true)
	e.mustSync()
	res := e.mustSync()
	if len(res.Lines) != 0 || len(res.Warnings) != 0 || res.Changed || res.Failed {
		t.Fatalf("expected silent no-op, got %+v", res)
	}
}

func TestVersionChange(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.68", false)
	e.mustSync()
	src := e.install(dv, "dataview", "dataview", "0.5.70", false)
	res := e.mustSync()
	if want := []string{"~ dataview 0.5.68 → 0.5.70"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
	if !res.Changed {
		t.Fatal("Changed = false")
	}
	if readFile(t, e.pluginFile("dataview", "main.js")) != readFile(t, filepath.Join(src, "main.js")) {
		t.Fatal("main.js not updated")
	}
	if got := e.record().Plugins["dataview"].Version; got != "0.5.70" {
		t.Fatalf("record version = %s", got)
	}
}

func TestUpdateDropsStylesNoLongerShipped(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.68", true)
	e.mustSync()
	if !exists(e.pluginFile("dataview", "styles.css")) {
		t.Fatal("styles.css should have been installed")
	}
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	if exists(e.pluginFile("dataview", "styles.css")) {
		t.Fatal("styles.css should have been deleted")
	}
	if _, ok := e.record().Plugins["dataview"].Files["styles.css"]; ok {
		t.Fatal("record still lists styles.css")
	}
}

func TestUserDisabledStaysDisabled(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.68", false)
	e.mustSync()
	v, _ := vault.Open(e.root)
	if err := v.SaveEnabled([]string{}); err != nil {
		t.Fatal(err)
	}
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	if got := e.enabled(); len(got) != 0 {
		t.Fatalf("enabled = %v, want empty", got)
	}
}

func TestDataJSONUntouched(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.68", false)
	data := e.pluginFile("dataview", "data.json")
	writeFile(t, data, `{"user":"settings"}`)
	e.mustSync()
	if readFile(t, data) != `{"user":"settings"}` {
		t.Fatal("data.json changed on install")
	}
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	if readFile(t, data) != `{"user":"settings"}` {
		t.Fatal("data.json changed on update")
	}
}

func TestHandInstalledUndeclaredUntouched(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	writeFile(t, e.pluginFile("calendar", "main.js"), "hand main")
	writeFile(t, e.pluginFile("calendar", "manifest.json"), `{"id":"calendar"}`)
	v, _ := vault.Open(e.root)
	if err := v.SaveEnabled([]string{"calendar"}); err != nil {
		t.Fatal(err)
	}
	e.mustSync()
	if readFile(t, e.pluginFile("calendar", "main.js")) != "hand main" ||
		readFile(t, e.pluginFile("calendar", "manifest.json")) != `{"id":"calendar"}` {
		t.Fatal("calendar was modified")
	}
	if got := e.enabled(); !reflect.DeepEqual(got, []string{"calendar", "dataview"}) {
		t.Fatalf("enabled = %v", got)
	}
	if _, ok := e.record().Plugins["calendar"]; ok {
		t.Fatal("calendar must not be recorded")
	}
}

func TestAdoptHandInstalled(t *testing.T) {
	e := newEnv(t, dv)
	src := e.install(dv, "dataview", "dataview", "0.5.70", false)
	writeFile(t, e.pluginFile("dataview", "main.js"), "old hand copy")
	res := e.mustSync()
	if len(res.Lines) != 1 || !strings.Contains(res.Lines[0], "(adopted") {
		t.Fatalf("Lines = %q", res.Lines)
	}
	if want := "+ dataview 0.5.70 (adopted hand-installed copy)"; res.Lines[0] != want {
		t.Fatalf("line = %q, want %q", res.Lines[0], want)
	}
	if readFile(t, e.pluginFile("dataview", "main.js")) != readFile(t, filepath.Join(src, "main.js")) {
		t.Fatal("main.js not overwritten")
	}
	if got := e.enabled(); len(got) != 0 {
		t.Fatalf("enabled = %v, want empty", got)
	}
	if _, ok := e.record().Plugins["dataview"]; !ok {
		t.Fatal("adopted plugin not recorded")
	}
}

func TestRestoresFilesChangedOutsideMise(t *testing.T) {
	e := newEnv(t, dv)
	src := e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	writeFile(t, e.pluginFile("dataview", "main.js"), "tampered")
	res := e.mustSync()
	if want := []string{"! dataview: files changed outside mise; restored 0.5.70"}; !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if len(res.Lines) != 0 || !res.Changed {
		t.Fatalf("unexpected result %+v", res)
	}
	if readFile(t, e.pluginFile("dataview", "main.js")) != readFile(t, filepath.Join(src, "main.js")) {
		t.Fatal("main.js not restored")
	}
}

func TestRestoresMissingFiles(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.mustSync()
	if err := os.Remove(e.pluginFile("dataview", "main.js")); err != nil {
		t.Fatal(err)
	}
	res := e.mustSync()
	if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], "restored 0.5.70") {
		t.Fatalf("Warnings = %q", res.Warnings)
	}
	if !exists(e.pluginFile("dataview", "main.js")) {
		t.Fatal("main.js not restored")
	}
}

func TestNotInstalledWarnsAndSkips(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.run.tools[dv][0].Installed = false
	res := e.mustSync()
	want := []string{
		"! obsidian:dataview: not installed — run mise install",
		"! skipping removals this run until all declared plugins are installed",
	}
	if !reflect.DeepEqual(res.Warnings, want) {
		t.Fatalf("Warnings = %q, want %q", res.Warnings, want)
	}
	if exists(filepath.Join(e.root, ".obsidian", "plugins", "dataview")) {
		t.Fatal("plugin folder created")
	}
	if res.Changed {
		t.Fatal("Changed = true")
	}
}

func TestDuplicatePluginIDIsFatal(t *testing.T) {
	a, b := "obsidian:alpha", "obsidian:beta"
	e := newEnv(t, a, b)
	e.install(a, "alpha", "dataview", "1.0.0", false)
	e.install(b, "beta", "dataview", "2.0.0", false)
	res, err := e.sync()
	if err == nil {
		t.Fatal("expected error")
	}
	for _, s := range []string{a, b, `"dataview"`} {
		if !strings.Contains(err.Error(), s) {
			t.Fatalf("error %q lacks %q", err, s)
		}
	}
	if len(res.Lines) != 0 {
		t.Fatalf("Lines = %q", res.Lines)
	}
	if exists(filepath.Join(e.root, ".obsidian", "plugins")) ||
		exists(filepath.Join(e.root, ".obsidian", "mise-managed.json")) ||
		exists(filepath.Join(e.root, ".obsidian", "community-plugins.json")) {
		t.Fatal("vault was modified")
	}
}

func TestIgnoresEntriesFromOutsideVault(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	parent := t.TempDir()
	e.run.tools[dv][0].Source.Path = filepath.Join(parent, "mise.toml")
	res := e.mustSync()
	if len(res.Lines) != 0 || res.Changed {
		t.Fatalf("unexpected result %+v", res)
	}
	if exists(filepath.Join(e.root, ".obsidian", "plugins", "dataview")) {
		t.Fatal("plugin installed from outside-vault entry")
	}
}

func TestIgnoresUndeclaredTools(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.install("obsidian:calendar", "calendar", "calendar", "1.0.0", false)
	res := e.mustSync()
	if want := []string{"+ dataview 0.5.70"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q", res.Lines)
	}
}

func TestPartialFailureContinues(t *testing.T) {
	bad, good := "obsidian:aaa-broken", "obsidian:dataview"
	e := newEnv(t, bad, good)
	dir := e.install(bad, "aaa-broken", "broken", "1.0.0", false)
	if err := os.Remove(filepath.Join(dir, "manifest.json")); err != nil {
		t.Fatal(err)
	}
	e.install(good, "dataview", "dataview", "0.5.70", false)
	res := e.mustSync()
	if !res.Failed {
		t.Fatal("Failed = false")
	}
	if len(res.Warnings) != 2 || !strings.HasPrefix(res.Warnings[0], "! "+bad+": ") ||
		res.Warnings[1] != "! skipping removals this run until all declared plugins are installed" {
		t.Fatalf("Warnings = %q", res.Warnings)
	}
	if want := []string{"+ dataview 0.5.70"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q", res.Lines)
	}
	if !exists(e.pluginFile("dataview", "main.js")) {
		t.Fatal("good plugin not installed")
	}
}

func TestMissingMainJSFailsPluginOnly(t *testing.T) {
	bad, good := "obsidian:aaa-broken", "obsidian:dataview"
	e := newEnv(t, bad, good)
	dir := e.install(bad, "aaa-broken", "broken", "1.0.0", false)
	if err := os.Remove(filepath.Join(dir, "main.js")); err != nil {
		t.Fatal(err)
	}
	e.install(good, "dataview", "dataview", "0.5.70", false)
	res := e.mustSync()
	if !res.Failed || len(res.Warnings) != 1 || !strings.HasPrefix(res.Warnings[0], "! broken: ") {
		t.Fatalf("unexpected result %+v", res)
	}
	if exists(filepath.Join(e.root, ".obsidian", "plugins", "broken")) {
		t.Fatal("broken plugin folder created")
	}
	if _, ok := e.record().Plugins["broken"]; ok {
		t.Fatal("broken plugin recorded")
	}
	if !exists(e.pluginFile("dataview", "main.js")) {
		t.Fatal("good plugin not installed")
	}
}

func TestUnsafePluginIDRejected(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "../../evil", "1.0.0", false)
	res := e.mustSync()
	if !res.Failed || res.Changed {
		t.Fatalf("unexpected result %+v", res)
	}
	if exists(filepath.Join(e.root, "evil")) || exists(filepath.Join(e.root, ".obsidian", "plugins")) {
		t.Fatal("wrote outside plugin folder")
	}
}

func TestNotAVault(t *testing.T) {
	_, err := Run(context.Background(), &fakeRunner{}, Options{Vault: t.TempDir()})
	if err == nil {
		t.Fatal("expected error")
	}
}

func TestSwitchingDeclaringKeyRetagsRecord(t *testing.T) {
	keyA, keyB := "obsidian:dataview", "obsidian:github:blacksmithgu/obsidian-dataview"
	e := newEnv(t, keyA)
	e.install(keyA, "dataview", "dataview", "0.5.70", true)
	e.mustSync()
	before := map[string]string{}
	for _, f := range vault.ReleaseFiles {
		before[f] = readFile(t, e.pluginFile("dataview", f))
	}

	// Redeclare the same plugin under a different key.
	writeFile(t, filepath.Join(e.root, "mise.toml"), fmt.Sprintf("[tools]\n%q = \"latest\"\n", keyB))
	writeFile(t, filepath.Join(e.root, "mise.lock"), fmt.Sprintf("[[tools.%q]]\nversion = \"1\"\n", keyB))
	e.run.tools = map[string][]mise.ToolEntry{keyB: e.run.tools[keyA]}

	res := e.mustSync()
	if len(res.Lines) != 0 || len(res.Warnings) != 0 || res.Changed || res.Failed {
		t.Fatalf("expected silent retag, got %+v", res)
	}
	if got := e.record().Plugins["dataview"].Tool; got != keyB {
		t.Fatalf("record Tool = %q, want %q", got, keyB)
	}
	for _, f := range vault.ReleaseFiles {
		if readFile(t, e.pluginFile("dataview", f)) != before[f] {
			t.Fatalf("%s changed", f)
		}
	}
	if got := e.enabled(); !reflect.DeepEqual(got, []string{"dataview"}) {
		t.Fatalf("enabled = %v", got)
	}
}

func TestNoLockIsFatal(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	if err := os.Remove(filepath.Join(e.root, "mise.lock")); err != nil {
		t.Fatal(err)
	}
	res, err := e.sync()
	if err == nil {
		t.Fatal("expected error")
	}
	// The vault root is symlink-resolved (macOS /var → /private/var).
	root, err2 := filepath.EvalSymlinks(e.root)
	if err2 != nil {
		t.Fatal(err2)
	}
	want := root + "/mise.lock not found.\n" +
		"Without it, machines sharing this vault can resolve different plugin versions.\n" +
		"Create it with:  touch mise.lock && mise install   (lockfiles must be enabled: mise settings set lockfile true)\n" +
		"Single-machine vault? Re-run with --allow-no-lock."
	if filepath.Separator == '/' && err.Error() != want {
		t.Fatalf("error = %q, want %q", err, want)
	}
	for _, s := range []string{"mise.lock not found", "--allow-no-lock"} {
		if !strings.Contains(err.Error(), s) {
			t.Fatalf("error %q lacks %q", err, s)
		}
	}
	if len(res.Lines) != 0 || res.Changed {
		t.Fatalf("unexpected result %+v", res)
	}
	if exists(filepath.Join(e.root, ".obsidian", "plugins")) ||
		exists(filepath.Join(e.root, ".obsidian", "mise-managed.json")) ||
		exists(filepath.Join(e.root, ".obsidian", "community-plugins.json")) {
		t.Fatal("vault was modified")
	}
}

func TestAllowNoLock(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	if err := os.Remove(filepath.Join(e.root, "mise.lock")); err != nil {
		t.Fatal(err)
	}
	res, err := Run(context.Background(), e.run, Options{Vault: e.root, AllowNoLock: true})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"+ dataview 0.5.70"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
}

func TestLockMissingToolIsFatal(t *testing.T) {
	tpl := "obsidian:templater-obsidian"
	e := newEnv(t, dv, tpl)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	e.install(tpl, "templater-obsidian", "templater-obsidian", "2.0.0", false)
	writeFile(t, filepath.Join(e.root, "mise.lock"), fmt.Sprintf("[[tools.%q]]\nversion = \"1\"\n", dv))
	res, err := e.sync()
	if err == nil {
		t.Fatal("expected error")
	}
	if want := "mise.lock has no entry for " + tpl + " — run mise install and commit mise.lock" +
		" (lockfiles must be enabled: mise settings set lockfile true)"; err.Error() != want {
		t.Fatalf("error = %q, want %q", err, want)
	}
	if len(res.Lines) != 0 || exists(filepath.Join(e.root, ".obsidian", "plugins")) {
		t.Fatal("vault was modified")
	}

	// --allow-no-lock skips the coverage check too.
	if _, err := Run(context.Background(), e.run, Options{Vault: e.root, AllowNoLock: true}); err != nil {
		t.Fatal(err)
	}
}

func TestLockCheckRunsBeforeMise(t *testing.T) {
	e := newEnv(t, dv)
	if err := os.Remove(filepath.Join(e.root, "mise.lock")); err != nil {
		t.Fatal(err)
	}
	_, err := Run(context.Background(), failingRunner{}, Options{Vault: e.root})
	if err == nil || !strings.Contains(err.Error(), "mise.lock not found") {
		t.Fatalf("err = %v", err)
	}
}

type failingRunner struct{}

func (failingRunner) LsCurrent(ctx context.Context, dir string) (map[string][]mise.ToolEntry, error) {
	return nil, fmt.Errorf("mise must not be called")
}

func TestLocalOnlyToolNeedsNoLockEntry(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	cal := "obsidian:calendar"
	writeFile(t, filepath.Join(e.root, "mise.local.toml"), fmt.Sprintf("[tools]\n%q = \"latest\"\n", cal))
	e.install(cal, "calendar", "calendar", "1.0.0", false)
	e.run.tools[cal][0].Source.Path = filepath.Join(e.root, "mise.local.toml")
	res := e.mustSync()
	if want := []string{"+ calendar 1.0.0", "+ dataview 0.5.70"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
}

// snapshotTree returns every file under root mapped to its bytes.
func snapshotTree(t *testing.T, root string) map[string]string {
	t.Helper()
	snap := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			snap[path+"/"] = ""
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			// Not followed: a link is recorded by where it points.
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			snap[path] = "symlink:" + target
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		snap[path] = string(b)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestDryRunWritesNothing(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	before := snapshotTree(t, e.root)
	res, err := Run(context.Background(), e.run, Options{Vault: e.root, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"+ dataview 0.5.70", "(dry run: no files changed)"}
	if !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
	if !res.Changed {
		t.Fatal("Changed should report what would change")
	}
	if after := snapshotTree(t, e.root); !reflect.DeepEqual(before, after) {
		t.Fatalf("vault changed during dry run:\nbefore %v\nafter  %v", before, after)
	}
}

func TestDryRunMatchesRealRun(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.68", false)
	e.mustSync()
	writeFile(t, e.pluginFile("dataview", "main.js"), "tampered")
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	dry, err := Run(context.Background(), e.run, Options{Vault: e.root, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	real := e.mustSync()
	if want := append(append([]string{}, real.Lines...), "(dry run: no files changed)"); !reflect.DeepEqual(dry.Lines, want) {
		t.Fatalf("dry Lines = %q, real %q", dry.Lines, real.Lines)
	}
	if !reflect.DeepEqual(dry.Warnings, real.Warnings) || dry.Changed != real.Changed || dry.Failed != real.Failed {
		t.Fatalf("dry %+v differs from real %+v", dry, real)
	}
}

func TestCheckPluginIDRejectsEmpty(t *testing.T) {
	if err := checkPluginID(""); err == nil {
		t.Fatal("empty plugin id accepted")
	}
}
