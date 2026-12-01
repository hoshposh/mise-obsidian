//go:build e2e && obsidian

package e2e

// Helpers for the tests that drive the running Obsidian app through its
// official CLI (Obsidian 1.12 or later, with the CLI turned on). Every call
// targets obsidianVault; arguments go to exec as a list, never a shell string.
//
// The suite writes only to a vault registered in Obsidian under that name. It
// adopts the vault by writing a marker file, and only when the vault is fresh
// (nothing but .obsidian/ and Welcome.md). After that it deletes the vault's
// notes, plugins and mise files on every test.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// obsidianVault is the vault the suite drives; OBSIDIAN_E2E_VAULT overrides it.
var obsidianVault = func() string {
	if v := os.Getenv("OBSIDIAN_E2E_VAULT"); v != "" {
		return v
	}
	return "mise-e2e-vault"
}()

const vaultMarker = ".mise-e2e-vault"

var (
	freshEntries = []string{".obsidian", "Welcome.md"}
	keepEntries  = []string{".obsidian", vaultMarker}
	// What a reset removes from .obsidian/: everything mise or a test puts there.
	resetConfigEntries = []string{"plugins", "community-plugins.json", "mise-managed.json"}
)

func unreachable() string {
	return fmt.Sprintf("Obsidian CLI could not reach vault %q. Open it in Obsidian and keep Obsidian running.", obsidianVault)
}

// cliSocketPath is the socket a running Obsidian listens on for the CLI.
// Without it, the obsidian binary launches the app instead of talking to it.
func cliSocketPath() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, ".obsidian-cli.sock")
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".obsidian-cli.sock")
}

// assertAppReachable fails fast when Obsidian is not running.
func assertAppReachable() error {
	conn, err := net.DialTimeout("unix", cliSocketPath(), 2*time.Second)
	if err != nil {
		return fmt.Errorf("%s\n%s: %v", unreachable(), cliSocketPath(), err)
	}
	return conn.Close()
}

var consoleLine = func(s string) bool {
	for _, lvl := range []string{"log", "info", "warn", "error", "debug"} {
		if strings.HasPrefix(s, "["+lvl+"] ") {
			return true
		}
	}
	return false
}

// parseOutput turns the CLI's printed result into a value: the "=> " prefix
// removed, console lines printed during an eval dropped, errors returned.
func parseOutput(stdout string) (string, error) {
	lines := strings.Split(strings.TrimSpace(stdout), "\n")
	for len(lines) > 1 && consoleLine(lines[0]) {
		lines = lines[1:]
	}
	text := strings.TrimSpace(strings.Join(lines, "\n"))
	switch {
	case strings.HasPrefix(text, "Error:"):
		return "", errors.New(text)
	case text == "Vault not found.":
		return "", fmt.Errorf("%s\n%s", unreachable(), text)
	case text == "(no output)":
		return "", nil
	}
	return strings.TrimPrefix(text, "=> "), nil
}

// obsidianCLI runs `obsidian vault=<obsidianVault> args...`.
func obsidianCLI(args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "obsidian", append([]string{"vault=" + obsidianVault}, args...)...)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		output := strings.TrimSpace(out.String() + "\n" + errb.String())
		if errors.Is(err, exec.ErrNotFound) || ctx.Err() != nil || strings.Contains(output, "Unable to connect to main process") {
			return "", fmt.Errorf("%s\n%v\n%s", unreachable(), err, output)
		}
		return "", fmt.Errorf("obsidian %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return parseOutput(out.String())
}

func mustObsidian(t *testing.T, args ...string) string {
	t.Helper()
	out, err := obsidianCLI(args...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// evalJSON evaluates expr in the app and decodes its JSON value into v.
func evalJSON(expr string, v any) error {
	out, err := obsidianCLI("eval", "code=JSON.stringify("+expr+")")
	if err != nil {
		return err
	}
	if out == "" {
		out = "null"
	}
	if err := json.Unmarshal([]byte(out), v); err != nil {
		return fmt.Errorf("eval %s: decode %q: %w", expr, out, err)
	}
	return nil
}

func mustEval[T any](t *testing.T, expr string) T {
	t.Helper()
	var v T
	if err := evalJSON(expr, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// waitFor polls fn until it returns true, failing with the last error or
// value it reported.
func waitFor(t *testing.T, what string, timeout time.Duration, fn func() (bool, string, error)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last string
	for {
		ok, seen, err := fn()
		if err != nil {
			last = err.Error()
		} else if ok {
			return
		} else {
			last = seen
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s; last seen: %s", what, last)
		}
		time.Sleep(150 * time.Millisecond)
	}
}

// reloadVault reloads the vault's window without saving (as after a sync) and
// waits for the new window to finish loading.
func reloadVault(t *testing.T) {
	t.Helper()
	mustObsidian(t, "eval", "code=window.__miseE2EStale = true")
	mustObsidian(t, "reload")
	waitFor(t, "the vault to reload", 30*time.Second, func() (bool, string, error) {
		var ready bool
		err := evalJSON("window.__miseE2EStale !== true && app.workspace.layoutReady", &ready)
		return ready, fmt.Sprint(ready), err
	})
}

// keepAwake turns off Chromium's background throttling for the vault's
// window. Otherwise, while the window is hidden or unfocused (the person is
// working in another app), Obsidian's timers run late: its delayed write of
// community-plugins.json then lands in a later test. It lasts for the life of
// the window, so it is applied again after the window is reopened.
func keepAwake(t *testing.T) {
	t.Helper()
	mustObsidian(t, "eval", "code=require('@electron/remote').getCurrentWebContents().setBackgroundThrottling(false); true")
}

// closeVault closes the vault's window, as a person closing the vault would,
// and waits until it is gone. Any CLI call for the vault reopens it, so the
// window reports its own unload by writing a file.
func closeVault(t *testing.T) {
	t.Helper()
	closed := filepath.Join(t.TempDir(), "closed")
	js, _ := json.Marshal(closed)
	mustObsidian(t, "eval", "code=window.addEventListener('unload', () => require('fs').writeFileSync("+string(js)+", 'closed')); setTimeout(() => window.close(), 100); true")
	waitFor(t, "the vault window to close", 15*time.Second, func() (bool, string, error) {
		_, err := os.Stat(closed)
		return err == nil, "", err
	})
	// let the app finish tearing the window down before anything reopens it
	time.Sleep(500 * time.Millisecond)
}

// openVault reopens the vault closeVault closed (any CLI call for it does)
// and waits for the window to finish loading.
func openVault(t *testing.T) {
	t.Helper()
	waitFor(t, "the vault to reopen", 30*time.Second, func() (bool, string, error) {
		var ready bool
		// fails while the window is still loading ("Command eval not found")
		err := evalJSON("app.workspace.layoutReady", &ready)
		return ready, fmt.Sprint(ready), err
	})
	keepAwake(t)
	mustObsidian(t, "dev:debug", "on") // a new window starts detached
}

// loadedPlugins reports which test plugins ran their onload, id -> the
// version baked into the main.js that ran.
func loadedPlugins(t *testing.T) map[string]string {
	t.Helper()
	m := mustEval[map[string]string](t, "window.__miseE2E ?? {}")
	if m == nil {
		m = map[string]string{}
	}
	return m
}

// waitLoaded waits until exactly want's plugins have loaded, at want's versions.
func waitLoaded(t *testing.T, want map[string]string) {
	t.Helper()
	waitFor(t, fmt.Sprintf("Obsidian to load %v", want), 15*time.Second, func() (bool, string, error) {
		var got map[string]string
		if err := evalJSON("window.__miseE2E ?? {}", &got); err != nil {
			return false, "", err
		}
		if len(got) != len(want) {
			return false, fmt.Sprint(got), nil
		}
		for id, v := range want {
			if got[id] != v {
				return false, fmt.Sprint(got), nil
			}
		}
		return true, "", nil
	})
}

// manifestVersions is app.plugins.manifests as id -> version.
func manifestVersions(t *testing.T) map[string]string {
	t.Helper()
	m := mustEval[map[string]string](t, "Object.fromEntries(Object.values(app.plugins.manifests).map(m => [m.id, m.version]))")
	if m == nil {
		m = map[string]string{}
	}
	return m
}

// capturedErrors returns uncaught errors and console.error messages since
// the last clearErrors.
func capturedErrors(t *testing.T) []string {
	t.Helper()
	var errs []string
	if out := mustObsidian(t, "dev:errors"); out != "" && out != "No errors captured." {
		errs = append(errs, out)
	}
	if out := mustObsidian(t, "dev:console", "level=error", "limit=200"); out != "" && out != "No console messages captured." {
		errs = append(errs, out)
	}
	return errs
}

func clearErrors(t *testing.T) {
	t.Helper()
	// dev:console captures nothing until the debugger is attached. It stays
	// attached across reloads but not when the window is closed and reopened.
	mustObsidian(t, "dev:debug", "on")
	mustObsidian(t, "dev:errors", "clear")
	mustObsidian(t, "dev:console", "clear")
}

// expectNoErrors fails when Obsidian captured an error since the last
// clearErrors, or when an enabled community plugin did not load. Errors logged
// while the window reloads are lost, so the second check is what catches a
// main.js that fails to load after a sync.
func expectNoErrors(t *testing.T) {
	t.Helper()
	if errs := capturedErrors(t); len(errs) > 0 {
		t.Errorf("Obsidian captured errors:\n%s", strings.Join(errs, "\n"))
	}
	if failed := mustEval[[]string](t, "[...app.plugins.enabledPlugins].filter(id => !app.plugins.plugins[id]?._loaded)"); len(failed) > 0 {
		t.Errorf("enabled plugins that did not load: %q", failed)
	}
}

// checkVaultSafe returns "" when the suite may write to the vault the CLI
// resolved, otherwise the reason it may not.
func checkVaultSafe(name string, entries []string, hasMarker bool) string {
	if name != obsidianVault {
		return fmt.Sprintf("The CLI resolved vault %q, not %q. The suite only writes to %q.", name, obsidianVault, obsidianVault)
	}
	if hasMarker {
		return ""
	}
	var extra []string
	for _, e := range entries {
		if !slices.Contains(freshEntries, e) {
			extra = append(extra, e)
		}
	}
	if len(extra) == 0 {
		return ""
	}
	return fmt.Sprintf("Vault %q has no %s marker and already holds %s. The suite only adopts a fresh vault; create a new, empty vault named %q.",
		name, vaultMarker, strings.Join(extra, ", "), obsidianVault)
}

var guardedVault string

// guardVault checks that the app is running and the vault is safe to write,
// adopts a fresh vault, and turns restricted mode off. Once per run.
func guardVault(t *testing.T) string {
	t.Helper()
	if guardedVault != "" {
		return guardedVault
	}
	if runtime.GOOS == "windows" {
		t.Skip("the Obsidian suite runs on Linux and macOS")
	}
	// The first CLI call of a run: without a running app, `obsidian` would
	// launch it and hang instead of answering.
	if err := assertAppReachable(); err != nil {
		t.Fatal(err)
	}
	dir := mustObsidian(t, "vault", "info=path")
	name := mustObsidian(t, "vault", "info=name")
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var entries []string
	for _, de := range des {
		entries = append(entries, de.Name())
	}
	hasMarker := slices.Contains(entries, vaultMarker)
	if reason := checkVaultSafe(name, entries, hasMarker); reason != "" {
		t.Fatal(reason)
	}
	if !hasMarker {
		writeFile(t, filepath.Join(dir, vaultMarker),
			"This vault belongs to the obsidian-mise end-to-end tests. Its notes, plugins and mise files are deleted on every run.\n")
	}
	keepAwake(t)
	if out := mustObsidian(t, "plugins:restrict"); out != "off" {
		mustObsidian(t, "plugins:restrict", "off")
		waitFor(t, "restricted mode to turn off", 30*time.Second, func() (bool, string, error) {
			var on bool
			err := evalJSON("app.plugins.isEnabled()", &on)
			return on, fmt.Sprint(on), err
		})
	}
	guardedVault = dir
	return dir
}

// resetVault puts the vault in a known state: no notes, no plugins, no mise
// files, and a window opened from that state. It returns the vault's path.
//
// The files are deleted while the vault's window is closed. With it open,
// deleting a loaded plugin's files makes Obsidian write its in-memory plugin
// list back to community-plugins.json (the behaviour the open-vault tests
// pin), and closing the window flushes any such write still pending, so
// either way one test's plugins would carry into the next.
func resetVault(t *testing.T) string {
	t.Helper()
	dir := guardVault(t)
	closeVault(t)
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range des {
		if !slices.Contains(keepEntries, de.Name()) {
			if err := os.RemoveAll(filepath.Join(dir, de.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, name := range resetConfigEntries {
		// RemoveAll removes a symlinked plugin folder's link, not its target.
		if err := os.RemoveAll(filepath.Join(dir, ".obsidian", name)); err != nil {
			t.Fatal(err)
		}
	}
	openVault(t)
	if got := mustEval[[]string](t, "[...app.plugins.enabledPlugins]"); len(got) != 0 {
		t.Fatalf("after reset Obsidian has plugins enabled: %q", got)
	}
	if got := manifestVersions(t); len(got) != 0 {
		t.Fatalf("after reset Obsidian still knows plugins %v", got)
	}
	if got := loadedPlugins(t); len(got) != 0 {
		t.Fatalf("after reset test plugins are still loaded: %v", got)
	}
	enabledFile := filepath.Join(dir, ".obsidian", "community-plugins.json")
	if _, err := os.Stat(enabledFile); !os.IsNotExist(err) {
		t.Fatalf("after reset %s exists again (stat err = %v)", enabledFile, err)
	}
	clearErrors(t)
	return dir
}

// newObsidianSandbox resets the vault and returns a sandbox whose mise uses
// it, with miseToml and an empty mise.lock written to it.
func newObsidianSandbox(t *testing.T, miseToml string) (*Sandbox, string) {
	t.Helper()
	vault := resetVault(t)
	s := newSandbox(t, obsidianFixture(t))
	s.AdoptVault(vault)
	writeFile(t, filepath.Join(vault, "mise.toml"), miseToml)
	writeFile(t, filepath.Join(vault, "mise.lock"), "")
	return s, vault
}

const (
	alphaID   = "mise-e2e-alpha"
	alphaRepo = "mise-e2e/alpha"
	betaID    = "mise-e2e-beta"
	betaRepo  = "mise-e2e/beta"
)

// realPluginFiles is a release Obsidian can load. Its onload records the
// version in window.__miseE2E[id], so a test can tell which build ran.
func realPluginFiles(id, version string) map[string]string {
	manifest, _ := json.Marshal(map[string]any{
		"id":            id,
		"name":          "mise e2e " + id,
		"version":       version,
		"minAppVersion": "1.0.0",
		"description":   "A test plugin for the obsidian-mise end-to-end tests.",
		"author":        "obsidian-mise tests",
		"isDesktopOnly": false,
	})
	return map[string]string{
		"main.js": fmt.Sprintf(`const { Plugin } = require("obsidian");
module.exports = class extends Plugin {
  onload() { (window.__miseE2E ??= {})[%[1]q] = %[2]q; }
  onunload() { if (window.__miseE2E) delete window.__miseE2E[%[1]q]; }
};
`, id, version),
		"manifest.json": string(manifest),
		"styles.css":    fmt.Sprintf("/* %s %s */\n", id, version),
	}
}

// obsidianFixture serves alpha (1.0.0, 1.1.0) and beta (1.0.0) as community plugins.
func obsidianFixture(t *testing.T) *Fixture {
	f := newFixture(t)
	f.AddPlugin(alphaID, alphaRepo)
	f.AddPlugin(betaID, betaRepo)
	f.AddRelease(alphaRepo, Release{Tag: "1.0.0", Files: realPluginFiles(alphaID, "1.0.0")})
	f.AddRelease(alphaRepo, Release{Tag: "1.1.0", Files: realPluginFiles(alphaID, "1.1.0")})
	f.AddRelease(betaRepo, Release{Tag: "1.0.0", Files: realPluginFiles(betaID, "1.0.0")})
	return f
}

// obsidianToml declares the given "id = version" pairs with the sync hook.
func obsidianToml(pins ...string) string {
	var b strings.Builder
	b.WriteString("[tools]\n")
	for i := 0; i+1 < len(pins); i += 2 {
		fmt.Fprintf(&b, "%q = %q\n", "obsidian:"+pins[i], pins[i+1])
	}
	b.WriteString("[hooks]\npostinstall = \"obsidian-mise sync\"\n")
	return b.String()
}

// obsidianReloadToml is obsidianToml with the hook asking obsidian-mise to
// reload the open vault after the sync.
func obsidianReloadToml(pins ...string) string {
	return strings.Replace(obsidianToml(pins...),
		`postinstall = "obsidian-mise sync"`,
		`postinstall = "obsidian-mise sync --reload-obsidian"`, 1)
}

func TestObsidianParseOutput(t *testing.T) {
	cases := []struct {
		in, want string
		err      bool
	}{
		{"=> 42\n", "42", false},
		{"[log] hello\n[warn] careful\n=> true\n", "true", false},
		{"(no output)\n", "", false},
		{"/path/to/vault\n", "/path/to/vault", false},
		{"Error: boom\n", "", true},
		{"Vault not found.\n", "", true},
	}
	for _, c := range cases {
		got, err := parseOutput(c.in)
		if (err != nil) != c.err || got != c.want {
			t.Errorf("parseOutput(%q) = %q, %v; want %q, err %v", c.in, got, err, c.want, c.err)
		}
	}
}

func TestObsidianCheckVaultSafe(t *testing.T) {
	if r := checkVaultSafe("other", nil, true); !strings.Contains(r, "not \""+obsidianVault+"\"") {
		t.Errorf("wrong vault: %q", r)
	}
	if r := checkVaultSafe(obsidianVault, []string{".obsidian", "Welcome.md"}, false); r != "" {
		t.Errorf("fresh vault refused: %q", r)
	}
	if r := checkVaultSafe(obsidianVault, []string{".obsidian", "Notes.md"}, false); !strings.Contains(r, "Notes.md") {
		t.Errorf("unmarked vault with notes: %q", r)
	}
	if r := checkVaultSafe(obsidianVault, []string{".obsidian", "Notes.md", vaultMarker}, true); r != "" {
		t.Errorf("marked vault refused: %q", r)
	}
}
