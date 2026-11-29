//go:build e2e

package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// vaultToml is the README's vault config, minus the line that installs the CLI.
const vaultToml = `[tools]
"obsidian:dataview" = "latest"
[hooks]
postinstall = "obsidian-mise sync"
`

const hookOnlyToml = `[tools]
[hooks]
postinstall = "obsidian-mise sync"
`

func pinnedToml(version string) string {
	return strings.Replace(vaultToml, `"latest"`, `"`+version+`"`, 1)
}

// newLockedVault creates a vault with an empty mise.lock for mise to fill in.
func newLockedVault(s *Sandbox, name, miseToml string) string {
	s.t.Helper()
	vault := s.NewVault(name, miseToml)
	writeFile(s.t, filepath.Join(vault, "mise.lock"), "")
	return vault
}

// mustMise runs mise and returns its combined output, failing the test on error.
func mustMise(t *testing.T, s *Sandbox, dir string, args ...string) string {
	t.Helper()
	stdout, stderr, err := s.Mise(dir, args...)
	if err != nil {
		t.Fatalf("mise %s: %v\nstdout: %s\nstderr: %s", strings.Join(args, " "), err, stdout, stderr)
	}
	return stdout + stderr
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sha(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// pluginHashes hashes every file in the vault's plugin folder for id.
func pluginHashes(t *testing.T, vault, id string) map[string]string {
	t.Helper()
	dir := filepath.Join(vault, ".obsidian", "plugins", id)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		out[e.Name()] = sha(b)
	}
	return out
}

// assertPlugin checks that the vault holds exactly the fixture's release files
// for id at version.
func assertPlugin(t *testing.T, vault, id, version string) {
	t.Helper()
	want := map[string]string{}
	for name, content := range pluginFiles(id, version) {
		want[name] = sha([]byte(content))
	}
	if got := pluginHashes(t, vault, id); !reflect.DeepEqual(got, want) {
		t.Errorf("%s plugin files in %s do not match release %s:\ngot  %v\nwant %v", id, vault, version, got, want)
	}
}

func readEnabled(t *testing.T, vault string) []string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(vault, ".obsidian", "community-plugins.json"))
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	if err := json.Unmarshal(b, &ids); err != nil {
		t.Fatal(err)
	}
	return ids
}

func lockHas(t *testing.T, vault, tool string) bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(vault, "mise.lock"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.Contains(string(b), `[[tools."`+tool+`"]]`)
}

func TestInstallSyncsViaHook(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	vault := newLockedVault(s, "vault", vaultToml)
	out := mustMise(t, s, vault, "install")
	assertPlugin(t, vault, "dataview", "0.5.70")
	if got := readEnabled(t, vault); !reflect.DeepEqual(got, []string{"dataview"}) {
		t.Errorf("enabled = %q, want [dataview]", got)
	}
	if !lockHas(t, vault, "obsidian:dataview") {
		t.Errorf("mise.lock has no obsidian:dataview entry")
	}
	if !strings.Contains(out, "Reload Obsidian to pick up plugin changes.") {
		t.Errorf("mise install output lacks the sync's reload line:\n%s", out)
	}
}

func TestVaultPathWithSpaces(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	// mise does not quote the vault path in hook commands, so the hook takes no
	// path argument and the CLI reads it from the environment instead.
	vault := newLockedVault(s, "My Vault", vaultToml)
	// Run from a subdirectory: the vault is where mise.toml is, not the cwd.
	sub := filepath.Join(vault, "notes")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	out := mustMise(t, s, sub, "install")
	for _, bad := range []string{"Postinstall hook", "error:"} {
		if strings.Contains(out, bad) {
			t.Errorf("mise install output contains %q:\n%s", bad, out)
		}
	}
	assertPlugin(t, vault, "dataview", "0.5.70")
}

func TestTwoVaultsDifferentPins(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	a := newLockedVault(s, "a", vaultToml)
	b := newLockedVault(s, "b", pinnedToml("0.5.68"))
	mustMise(t, s, a, "install")
	mustMise(t, s, b, "install")
	assertPlugin(t, a, "dataview", "0.5.70")
	assertPlugin(t, b, "dataview", "0.5.68")
}

func TestSecondVaultSameVersionStillSyncs(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	a := newLockedVault(s, "a", vaultToml)
	b := newLockedVault(s, "b", vaultToml)
	mustMise(t, s, a, "install")
	// dataview 0.5.70 is already in mise's store, so mise installs nothing here.
	mustMise(t, s, b, "install")
	assertPlugin(t, b, "dataview", "0.5.70")
}

func TestUseSyncs(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	vault := newLockedVault(s, "vault", vaultToml)
	mustMise(t, s, vault, "install")
	assertPlugin(t, vault, "dataview", "0.5.70")
	// mise runs the hook before it rewrites mise.toml; the hook syncs the
	// version mise just installed.
	mustMise(t, s, vault, "use", "obsidian:dataview@0.5.68")
	assertPlugin(t, vault, "dataview", "0.5.68")
}

func TestUseNewPluginNeedsInstall(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	vault := newLockedVault(s, "vault", hookOnlyToml)
	// The hook runs before mise adds the tool to mise.toml, so the vault does
	// not declare it yet and the hook leaves it alone.
	mustMise(t, s, vault, "use", "obsidian:dataview@0.5.68")
	if _, err := os.Stat(filepath.Join(vault, ".obsidian", "plugins", "dataview")); !os.IsNotExist(err) {
		t.Fatalf("mise use synced a plugin the vault did not declare yet (stat err = %v)", err)
	}
	mustMise(t, s, vault, "install")
	assertPlugin(t, vault, "dataview", "0.5.68")
}

func TestDropFromConfigRemoves(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	vault := newLockedVault(s, "vault", vaultToml)
	mustMise(t, s, vault, "install")
	assertPlugin(t, vault, "dataview", "0.5.70")
	writeFile(t, filepath.Join(vault, "mise.toml"), hookOnlyToml)
	mustMise(t, s, vault, "install")
	if _, err := os.Stat(filepath.Join(vault, ".obsidian", "plugins", "dataview", "main.js")); !os.IsNotExist(err) {
		t.Errorf("main.js still present after dropping the tool (stat err = %v)", err)
	}
}

func TestNoLockFailsHook(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	vault := s.NewVault("vault", vaultToml)
	stdout, stderr, _ := s.Mise(vault, "install")
	if !strings.Contains(stdout+stderr, "mise.lock not found") {
		t.Errorf("mise install output lacks %q:\nstdout: %s\nstderr: %s", "mise.lock not found", stdout, stderr)
	}
}

// gitattributes is the README's recommended .gitattributes for a vault repo.
// mise rewrites mise.lock, and obsidian-mise writes mise-managed.json, with LF
// endings, so both are pinned to LF to keep core.autocrlf clones clean.
const gitattributes = `.obsidian/plugins/** -text
mise.lock text eol=lf
.obsidian/mise-managed.json text eol=lf
`

// git runs git in dir with a fixed identity and no signing, so the test does
// not depend on the user's git config.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid", "-c", "commit.gpgsign=false"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func TestTwoMachinesViaGit(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	f := versionsFixture(t)
	machineA := newSandbox(t, f)
	machineB := newSandbox(t, f)

	// Machine A sets up the vault and commits it.
	a := newLockedVault(machineA, "vault", vaultToml)
	writeFile(t, filepath.Join(a, ".gitattributes"), gitattributes)
	git(t, a, "init", "-q")
	mustMise(t, machineA, a, "install")
	assertPlugin(t, a, "dataview", "0.5.70")
	git(t, a, "add", "-A")
	git(t, a, "commit", "-q", "-m", "vault")

	// Machine B clones with CRLF conversion on and installs.
	b := filepath.Join(machineB.root, "vault")
	git(t, machineB.root, "clone", "-q", "-c", "core.autocrlf=true", a, b)
	checkCleanInstall(t, machineB, b, "after clone")
	if got, want := pluginHashes(t, b, "dataview"), pluginHashes(t, a, "dataview"); !reflect.DeepEqual(got, want) {
		t.Errorf("machine B plugin hashes = %v, want machine A's %v", got, want)
	}

	// A new release: A upgrades and commits, B pulls and installs.
	f.AddRelease(dataviewRepo, Release{Tag: "0.5.71", CreatedAt: "2025-06-01T00:00:00Z", Files: pluginFiles("dataview", "0.5.71")})
	mustMise(t, machineA, a, "up")
	assertPlugin(t, a, "dataview", "0.5.71")
	git(t, a, "add", "-A")
	git(t, a, "commit", "-q", "-m", "dataview 0.5.71")

	git(t, b, "pull", "-q", "--ff-only")
	checkCleanInstall(t, machineB, b, "after pull")
	assertPlugin(t, b, "dataview", "0.5.71")
}

// checkCleanInstall runs `mise install` in a vault whose plugin files came
// from git and checks that the hook's sync ran without complaint and left the
// working tree clean. The files are already correct, so a sync that failed or
// never ran would look the same on disk; a direct sync afterwards must find
// nothing to do.
func checkCleanInstall(t *testing.T, s *Sandbox, vault, when string) {
	t.Helper()
	out := mustMise(t, s, vault, "install")
	// mise exits 0 when the hook fails, printing "Postinstall hook ... failed".
	for _, bad := range []string{"changed outside mise", "Postinstall hook", "error:"} {
		if strings.Contains(out, bad) {
			t.Errorf("mise install %s: output contains %q:\n%s", when, bad, out)
		}
	}
	if st := git(t, vault, "status", "--porcelain"); st != "" {
		t.Errorf("working tree dirty after mise install %s:\n%s", when, st)
	}

	cmd := exec.Command(binPath, "sync", "--vault", vault)
	cmd.Dir = vault
	cmd.Env = s.environ()
	var stdout, stderr strings.Builder
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("obsidian-mise sync %s: err = %v, want a silent no-op\nstdout: %s\nstderr: %s", when, err, stdout.String(), stderr.String())
	}
	if st := git(t, vault, "status", "--porcelain"); st != "" {
		t.Errorf("working tree dirty after obsidian-mise sync %s:\n%s", when, st)
	}
}

// A plugin folder that is a symlink (here, to the plugin's development repo)
// must never be written through.
func TestSymlinkedPluginFolderUntouched(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	vault := newLockedVault(s, "vault", vaultToml)
	devRepo := filepath.Join(s.root, "dev", "dataview")
	if err := os.MkdirAll(devRepo, 0o755); err != nil {
		t.Fatal(err)
	}
	const devMain = "// dataview development build\n"
	writeFile(t, filepath.Join(devRepo, "main.js"), devMain)
	plugins := filepath.Join(vault, ".obsidian", "plugins")
	if err := os.MkdirAll(plugins, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(devRepo, filepath.Join(plugins, "dataview")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	out := mustMise(t, s, vault, "install")
	if got, err := os.ReadFile(filepath.Join(devRepo, "main.js")); err != nil || string(got) != devMain {
		t.Errorf("dev repo main.js = %q (err %v), want it unchanged", got, err)
	}
	for _, name := range []string{"manifest.json", "styles.css"} {
		if _, err := os.Stat(filepath.Join(devRepo, name)); !os.IsNotExist(err) {
			t.Errorf("%s written into the dev repo (stat err = %v)", name, err)
		}
	}
	if !strings.Contains(out, "is a symlink to") {
		t.Errorf("mise install output lacks the symlink warning:\n%s", out)
	}
	if strings.Contains(out, "Postinstall hook") {
		t.Errorf("mise install output reports a hook failure:\n%s", out)
	}
}
