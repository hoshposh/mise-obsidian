package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hoshposh/mise-obsidian/cli/internal/mise"
)

type fakeRunner struct {
	tools map[string][]mise.ToolEntry
	onLs  func() // optional hook, runs when mise is queried (after the vault's state files are loaded)
}

func (f *fakeRunner) LsCurrent(ctx context.Context, dir string) (map[string][]mise.ToolEntry, error) {
	if f.onLs != nil {
		f.onLs()
	}
	return f.tools, nil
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

// newVault creates a vault declaring and locking tools, plus a fake store
// entry for each. A tool named in broken has no main.js in its store entry.
func newVault(t *testing.T, tools []string, broken ...string) (string, *fakeRunner) {
	t.Helper()
	root, store := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".obsidian"), 0o755); err != nil {
		t.Fatal(err)
	}
	var toml, lock strings.Builder
	toml.WriteString("[tools]\n")
	runner := &fakeRunner{tools: map[string][]mise.ToolEntry{}}
	for i, tool := range tools {
		fmt.Fprintf(&toml, "%q = \"latest\"\n", tool)
		fmt.Fprintf(&lock, "[[tools.%q]]\nversion = \"1\"\n\n", tool)
		id := fmt.Sprintf("plugin-%d", i)
		dir := filepath.Join(store, id, "1.0.0")
		if !contains(broken, tool) {
			writeFile(t, filepath.Join(dir, "main.js"), "main "+id)
		}
		writeFile(t, filepath.Join(dir, "manifest.json"), fmt.Sprintf(`{"id":%q}`, id))
		runner.tools[tool] = []mise.ToolEntry{{
			Version:     "1.0.0",
			InstallPath: dir,
			Source:      mise.Source{Type: "mise.toml", Path: filepath.Join(root, "mise.toml")},
			Installed:   true,
			Active:      true,
		}}
	}
	writeFile(t, filepath.Join(root, "mise.toml"), toml.String())
	writeFile(t, filepath.Join(root, "mise.lock"), lock.String())
	return root, runner
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func runCLI(t *testing.T, m mise.Runner, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	return runCLIWith(t, m, failReloader{t}, args...)
}

func runCLIWith(t *testing.T, m mise.Runner, rl reloader, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = run(args, &out, &errb, m, rl)
	return code, out.String(), errb.String()
}

// failReloader fails the test if anything asks Obsidian to reload.
type failReloader struct{ t *testing.T }

func (f failReloader) Reload(context.Context, string) (string, error) {
	f.t.Helper()
	f.t.Fatal("unexpected Obsidian reload")
	return "", nil
}

// fakeReloader records the vault roots it was asked to reload.
type fakeReloader struct {
	roots []string
	name  string
	err   error
}

func (f *fakeReloader) Reload(_ context.Context, root string) (string, error) {
	f.roots = append(f.roots, root)
	return f.name, f.err
}

const wantReload = "Reload Obsidian to pick up plugin changes."

func TestVersionFlag(t *testing.T) {
	code, out, _ := runCLI(t, &fakeRunner{}, "--version")
	if code != 0 || out != "obsidian-mise dev\n" {
		t.Fatalf("code=%d stdout=%q", code, out)
	}
}

func TestUnknownCommand(t *testing.T) {
	code, _, errOut := runCLI(t, &fakeRunner{}, "frob")
	if code != 2 || !strings.Contains(errOut, "usage") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestNoCommand(t *testing.T) {
	code, _, errOut := runCLI(t, &fakeRunner{})
	if code != 2 || !strings.Contains(errOut, "usage") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestSyncBadFlag(t *testing.T) {
	code, _, errOut := runCLI(t, &fakeRunner{}, "sync", "--bogus")
	if code != 2 || !strings.Contains(errOut, "usage") {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestSyncNotVault(t *testing.T) {
	dir := t.TempDir()
	code, _, errOut := runCLI(t, &fakeRunner{}, "sync", "--vault", dir)
	if code != 1 || !strings.HasPrefix(errOut, "error:") || !strings.Contains(errOut, dir) {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
}

func TestSyncPrintsReload(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	code, out, errOut := runCLI(t, m, "sync", "--vault", root)
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	lines := strings.Split(strings.TrimRight(out, "\n"), "\n")
	if last := lines[len(lines)-1]; last != wantReload {
		t.Fatalf("last line %q; stdout=%q", last, out)
	}
	if !strings.Contains(out, "+ plugin-0 1.0.0") {
		t.Fatalf("missing install line: %q", out)
	}
	if _, err := os.Stat(filepath.Join(root, ".obsidian", "plugins", "plugin-0", "main.js")); err != nil {
		t.Fatal(err)
	}
}

func TestSyncNoChangeNoReload(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	if code, _, errOut := runCLI(t, m, "sync", "--vault", root); code != 0 {
		t.Fatalf("first sync: code=%d stderr=%q", code, errOut)
	}
	code, out, _ := runCLI(t, m, "sync", "--vault", root)
	if code != 0 || strings.Contains(out, wantReload) {
		t.Fatalf("code=%d stdout=%q", code, out)
	}
}

func TestSyncDryRunNoReload(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	code, out, errOut := runCLI(t, m, "sync", "--vault", root, "--dry-run")
	if code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if strings.Contains(out, wantReload) || !strings.Contains(out, "dry run") {
		t.Fatalf("stdout=%q", out)
	}
	if _, err := os.Stat(filepath.Join(root, ".obsidian", "plugins", "plugin-0")); err == nil {
		t.Fatal("dry run wrote plugin files")
	}
}

func TestSyncDefaultsVaultToCwd(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	t.Chdir(root)
	code, out, errOut := runCLI(t, m, "sync")
	if code != 0 || !strings.Contains(out, "+ plugin-0 1.0.0") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestSyncAllowNoLock(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	if err := os.Remove(filepath.Join(root, "mise.lock")); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runCLI(t, m, "sync", "--vault", root)
	if code != 1 || !strings.Contains(errOut, "--allow-no-lock") {
		t.Fatalf("without flag: code=%d stderr=%q", code, errOut)
	}
	code, _, errOut = runCLI(t, m, "sync", "--vault", root, "--allow-no-lock")
	if code != 0 {
		t.Fatalf("with flag: code=%d stderr=%q", code, errOut)
	}
}

func TestSyncPartialFailureExit1(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a", "obsidian:b"}, "obsidian:b")
	code, out, errOut := runCLI(t, m, "sync", "--vault", root)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if !strings.Contains(out, "+ plugin-0 1.0.0") {
		t.Fatalf("good plugin not reported: %q", out)
	}
	if !strings.Contains(errOut, "plugin-1") {
		t.Fatalf("failure not on stderr: %q", errOut)
	}
}

func TestSyncPrintsResultBeforeFatalError(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	// After sync has loaded community-plugins.json (absent), put a non-empty
	// directory in its place. Plugin files copy fine, then SaveEnabled fails,
	// so Run returns a populated Result together with an error. Works on every OS.
	m.onLs = func() {
		writeFile(t, filepath.Join(root, ".obsidian", "community-plugins.json", "x"), "")
	}

	code, out, errOut := runCLI(t, m, "sync", "--vault", root)
	if code != 1 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
	if !strings.Contains(out, "+ plugin-0 1.0.0") {
		t.Fatalf("lines not printed before error: %q", out)
	}
	if strings.Contains(out, wantReload) {
		t.Fatalf("reload printed despite error: %q", out)
	}
	if !strings.Contains(errOut, "error:") {
		t.Fatalf("stderr=%q", errOut)
	}
}

func TestSyncHookModeFromEnv(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	writeFile(t, filepath.Join(root, "mise.lock"), "") // mise writes it after the hook
	e := m.tools["obsidian:a"][0]
	t.Setenv("MISE_INSTALLED_TOOLS", fmt.Sprintf(`[{"name":"obsidian:a","version":%q,"install_path":%q}]`, e.Version, e.InstallPath))
	code, out, errOut := runCLI(t, m, "sync", "--vault", root)
	if code != 0 || !strings.Contains(out, "+ plugin-0 1.0.0") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestSyncMalformedInstalledToolsEnv(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	writeFile(t, filepath.Join(root, "mise.lock"), "")
	t.Setenv("MISE_INSTALLED_TOOLS", "not json")
	code, _, errOut := runCLI(t, m, "sync", "--vault", root)
	if !strings.Contains(errOut, "! ignoring malformed MISE_INSTALLED_TOOLS\n") {
		t.Fatalf("stderr lacks the warning: %q", errOut)
	}
	// Normal mode: the lock must cover the declared tools.
	if code != 1 || !strings.Contains(errOut, "mise.lock has no entry for obsidian:a") {
		t.Fatalf("code=%d stderr=%q, want the lock coverage error", code, errOut)
	}
}

// hookEnv puts the process in postinstall-hook mode for newVault's first tool.
func hookEnv(t *testing.T, m *fakeRunner) {
	t.Helper()
	e := m.tools["obsidian:a"][0]
	t.Setenv("MISE_INSTALLED_TOOLS", fmt.Sprintf(`[{"name":"obsidian:a","version":%q,"install_path":%q}]`, e.Version, e.InstallPath))
}

func TestSyncHookModeUsesMiseConfigRoot(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	hookEnv(t, m)
	t.Setenv("MISE_CONFIG_ROOT", root)
	t.Chdir(t.TempDir()) // not a vault: only MISE_CONFIG_ROOT can find it
	code, out, errOut := runCLI(t, m, "sync")
	if code != 0 || !strings.Contains(out, "+ plugin-0 1.0.0") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestSyncVaultFlagBeatsMiseConfigRoot(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	hookEnv(t, m)
	t.Setenv("MISE_CONFIG_ROOT", t.TempDir()) // not a vault
	code, out, errOut := runCLI(t, m, "sync", "--vault", root)
	if code != 0 || !strings.Contains(out, "+ plugin-0 1.0.0") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestSyncIgnoresMiseConfigRootOutsideHookMode(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	t.Setenv("MISE_CONFIG_ROOT", t.TempDir()) // not a vault
	t.Chdir(root)
	code, out, errOut := runCLI(t, m, "sync")
	if code != 0 || !strings.Contains(out, "+ plugin-0 1.0.0") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}
