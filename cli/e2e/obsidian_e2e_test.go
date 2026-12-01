//go:build e2e && obsidian

package e2e

// End-to-end tests against the running Obsidian app: what Obsidian makes of
// the files a sync writes. See obsidian_test.go for the setup they need.

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/hoshposh/mise-obsidian/cli/internal/obsidian"
)

func TestObsidianLoadsSyncedPlugin(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	reloadVault(t)

	waitLoaded(t, map[string]string{alphaID: "1.0.0"})
	if got := manifestVersions(t); !reflect.DeepEqual(got, map[string]string{alphaID: "1.0.0"}) {
		t.Errorf("manifests = %v, want %s 1.0.0", got, alphaID)
	}
	expectNoErrors(t)
}

func TestObsidianLoadsUpgradedPlugin(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	reloadVault(t)
	waitLoaded(t, map[string]string{alphaID: "1.0.0"})

	writeFile(t, filepath.Join(vault, "mise.toml"), obsidianToml(alphaID, "1.1.0"))
	mustMise(t, s, vault, "install")
	reloadVault(t)

	waitLoaded(t, map[string]string{alphaID: "1.1.0"})
	if got := manifestVersions(t)[alphaID]; got != "1.1.0" {
		t.Errorf("manifest version = %q, want 1.1.0", got)
	}
	expectNoErrors(t)
}

// The README's advice: close the vault before a sync that removes plugins.
func TestObsidianDropsRemovedPluginWithVaultClosed(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0", betaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	reloadVault(t)
	waitLoaded(t, map[string]string{alphaID: "1.0.0", betaID: "1.0.0"})

	closeVault(t)
	writeFile(t, filepath.Join(vault, "mise.toml"), obsidianToml(alphaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	openVault(t)

	waitLoaded(t, map[string]string{alphaID: "1.0.0"})
	if _, ok := manifestVersions(t)[betaID]; ok {
		t.Errorf("Obsidian still lists %s after it was dropped from mise.toml", betaID)
	}
	if got := readEnabled(t, vault); !reflect.DeepEqual(got, []string{alphaID}) {
		t.Errorf("enabled = %q, want [%s]", got, alphaID)
	}
	expectNoErrors(t)
}

// The README's advice: close the vault before a sync that upgrades plugins.
func TestObsidianEnablesNewPluginBesideUpgradeWithVaultClosed(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	reloadVault(t)
	waitLoaded(t, map[string]string{alphaID: "1.0.0"})

	closeVault(t)
	writeFile(t, filepath.Join(vault, "mise.toml"), obsidianToml(alphaID, "1.1.0", betaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	openVault(t)

	waitLoaded(t, map[string]string{alphaID: "1.1.0", betaID: "1.0.0"})
	expectNoErrors(t)
}

// When the files of a plugin Obsidian has loaded change or disappear,
// Obsidian rewrites community-plugins.json from its in-memory list shortly
// after (about half a second, on a timer that runs late in a throttled
// background window), undoing the sync's edit of that file. These two tests pin
// that behaviour, which is why the README says to close the vault before a
// sync that upgrades or removes plugins. If one fails because the sync's list
// now survives, Obsidian has changed and that advice can be relaxed.

const obsidianStillRewrites = "Obsidian no longer rewrites community-plugins.json after a sync with the vault open; the README's close-the-vault advice can be relaxed"

func TestObsidianRemovalWithVaultOpenIsUndone(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0", betaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	reloadVault(t)
	waitLoaded(t, map[string]string{alphaID: "1.0.0", betaID: "1.0.0"})

	writeFile(t, filepath.Join(vault, "mise.toml"), obsidianToml(alphaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	if got := readEnabled(t, vault); slices.Contains(got, betaID) {
		t.Fatalf("right after sync enabled = %q, want %s removed", got, betaID)
	}
	deadline := time.Now().Add(10 * time.Second)
	for !slices.Contains(readEnabled(t, vault), betaID) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: enabled = %q", obsidianStillRewrites, readEnabled(t, vault))
		}
		time.Sleep(150 * time.Millisecond)
	}
	// Left enabled with no files: after a reload Obsidian has no manifest for it.
	reloadVault(t)
	waitLoaded(t, map[string]string{alphaID: "1.0.0"})
	if _, ok := manifestVersions(t)[betaID]; ok {
		t.Errorf("Obsidian lists a manifest for %s after its files were removed", betaID)
	}
}

func TestObsidianUpgradeWithVaultOpenDisablesNewPlugin(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	reloadVault(t)
	waitLoaded(t, map[string]string{alphaID: "1.0.0"})

	writeFile(t, filepath.Join(vault, "mise.toml"), obsidianToml(alphaID, "1.1.0", betaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	if got := readEnabled(t, vault); !slices.Contains(got, betaID) {
		t.Fatalf("right after sync enabled = %q, want %s added", got, betaID)
	}
	deadline := time.Now().Add(10 * time.Second)
	for slices.Contains(readEnabled(t, vault), betaID) {
		if time.Now().After(deadline) {
			t.Fatalf("%s: enabled = %q", obsidianStillRewrites, readEnabled(t, vault))
		}
		time.Sleep(150 * time.Millisecond)
	}
	// beta's files are installed, but it stays off after a reload.
	reloadVault(t)
	waitLoaded(t, map[string]string{alphaID: "1.1.0"})
	if got := manifestVersions(t)[betaID]; got != "1.0.0" {
		t.Errorf("manifest version for %s = %q, want 1.0.0 (installed but disabled)", betaID, got)
	}
	expectNoErrors(t)
}

// The README says syncing with the vault open is safe: Obsidian does not
// write its in-memory plugin list back when other settings change.
func TestObsidianSettingsChangeAfterSyncKeepsEnabledList(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0"))
	mustMise(t, s, vault, "install") // the vault is open and not reloaded
	want := []string{alphaID}
	if got := readEnabled(t, vault); !reflect.DeepEqual(got, want) {
		t.Fatalf("after sync enabled = %q, want %q", got, want)
	}

	// An app setting (app.json) and a core plugin (core-plugins.json).
	mustObsidian(t, "eval", "code=app.vault.setConfig('showLineNumber', true)")
	mustObsidian(t, "eval", "code=app.internalPlugins.plugins['word-count'].disable(true)")
	waitFor(t, "Obsidian to save the settings", 10*time.Second, func() (bool, string, error) {
		app, err := os.ReadFile(filepath.Join(vault, ".obsidian", "app.json"))
		if err != nil {
			return false, "", err
		}
		core, err := os.ReadFile(filepath.Join(vault, ".obsidian", "core-plugins.json"))
		if err != nil {
			return false, "", err
		}
		ok := strings.Contains(string(app), `"showLineNumber": true`) && strings.Contains(string(core), `"word-count": false`)
		return ok, string(app) + string(core), nil
	})
	t.Cleanup(func() {
		_, _ = obsidianCLI("eval", "code=app.vault.setConfig('showLineNumber', false)")
		_, _ = obsidianCLI("eval", "code=app.internalPlugins.plugins['word-count'].enable(true)")
	})

	if got := readEnabled(t, vault); !reflect.DeepEqual(got, want) {
		t.Errorf("after a settings change enabled = %q, want %q", got, want)
	}
	reloadVault(t)
	waitLoaded(t, map[string]string{alphaID: "1.0.0"})
	expectNoErrors(t)
}

// Turning a community plugin on or off before reloading writes Obsidian's
// in-memory list, which lacks what the sync added. This pins the README's
// "reload before turning community plugins on or off". If it fails because
// Obsidian now keeps the synced plugin, that README advice can be relaxed.
func TestObsidianTogglingBeforeReloadDropsSyncedPlugin(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0"))
	// A plugin installed by hand, enabled and loaded before the sync.
	const handID = "mise-e2e-hand"
	hand := filepath.Join(vault, ".obsidian", "plugins", handID)
	if err := os.MkdirAll(hand, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range realPluginFiles(handID, "1.0.0") {
		writeFile(t, filepath.Join(hand, name), content)
	}
	writeFile(t, filepath.Join(vault, ".obsidian", "community-plugins.json"), `["`+handID+`"]`)
	reloadVault(t)
	waitLoaded(t, map[string]string{handID: "1.0.0"})

	mustMise(t, s, vault, "install")
	if got := readEnabled(t, vault); !slices.Contains(got, alphaID) || !slices.Contains(got, handID) {
		t.Fatalf("after sync enabled = %q, want both %s and %s", got, handID, alphaID)
	}

	mustObsidian(t, "plugin:disable", "id="+handID, "filter=community")
	waitFor(t, "Obsidian to save its plugin list", 10*time.Second, func() (bool, string, error) {
		got := readEnabled(t, vault)
		return !slices.Contains(got, handID), strings.Join(got, ","), nil
	})
	if got := readEnabled(t, vault); slices.Contains(got, alphaID) {
		t.Errorf("enabled = %q still has %s: Obsidian no longer overwrites the synced list, so the README's reload-before-toggling advice can be relaxed", got, alphaID)
	}
	expectNoErrors(t)
}

// A plugin folder symlinked to a development build is left alone by sync,
// and Obsidian keeps loading the development build.
func TestObsidianLoadsSymlinkedDevPluginAfterSync(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0"))
	dev := filepath.Join(t.TempDir(), alphaID)
	if err := os.MkdirAll(dev, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range realPluginFiles(alphaID, "0.0.0-dev") {
		writeFile(t, filepath.Join(dev, name), content)
	}
	plugins := filepath.Join(vault, ".obsidian", "plugins")
	if err := os.MkdirAll(plugins, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dev, filepath.Join(plugins, alphaID)); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(vault, ".obsidian", "community-plugins.json"), `["`+alphaID+`"]`)

	out := mustMise(t, s, vault, "install")
	if !strings.Contains(out, "is a symlink to") {
		t.Errorf("mise install output lacks the symlink warning:\n%s", out)
	}
	reloadVault(t)

	waitLoaded(t, map[string]string{alphaID: "0.0.0-dev"})
	expectNoErrors(t)
}

// With --reload-obsidian the hook reloads the open vault right after the sync,
// before Obsidian's delayed rewrite of community-plugins.json can undo it (the
// two tests above pin that rewrite when nothing reloads).

// syncAndAwaitReload runs `mise install` with the vault open and waits for the
// reload the hook triggers to finish.
func syncAndAwaitReload(t *testing.T, s *Sandbox, vault string) string {
	t.Helper()
	mustObsidian(t, "eval", "code=window.__miseE2EStale = true")
	out := mustMise(t, s, vault, "install")
	if !strings.Contains(out, "Reloaded Obsidian (vault "+obsidianVault+").") {
		t.Fatalf("install output lacks the reload line:\n%s", out)
	}
	waitFor(t, "the hook's reload to finish", 30*time.Second, func() (bool, string, error) {
		var ready bool
		err := evalJSON("window.__miseE2EStale !== true && app.workspace.layoutReady", &ready)
		return ready, fmt.Sprint(ready), err
	})
	keepAwake(t)
	return out
}

// holdsFor checks cond every 150ms for d and fails at the first violation.
func holdsFor(t *testing.T, d time.Duration, what string, cond func() (bool, string)) {
	t.Helper()
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(150 * time.Millisecond) {
		if ok, got := cond(); !ok {
			t.Fatalf("%s broke: %s", what, got)
		}
	}
}

func TestObsidianReloadFlagKeepsRemoval(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0", betaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	reloadVault(t)
	keepAwake(t)
	waitLoaded(t, map[string]string{alphaID: "1.0.0", betaID: "1.0.0"})

	writeFile(t, filepath.Join(vault, "mise.toml"), obsidianReloadToml(alphaID, "1.0.0"))
	syncAndAwaitReload(t, s, vault)
	holdsFor(t, 10*time.Second, betaID+" stays out of community-plugins.json", func() (bool, string) {
		got := readEnabled(t, vault)
		return !slices.Contains(got, betaID), fmt.Sprint(got)
	})
	waitLoaded(t, map[string]string{alphaID: "1.0.0"})
}

func TestObsidianReloadFlagKeepsNewPluginBesideUpgrade(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	reloadVault(t)
	keepAwake(t)
	waitLoaded(t, map[string]string{alphaID: "1.0.0"})

	writeFile(t, filepath.Join(vault, "mise.toml"), obsidianReloadToml(alphaID, "1.1.0", betaID, "1.0.0"))
	syncAndAwaitReload(t, s, vault)
	holdsFor(t, 10*time.Second, betaID+" stays enabled", func() (bool, string) {
		got := readEnabled(t, vault)
		return slices.Contains(got, betaID), fmt.Sprint(got)
	})
	waitLoaded(t, map[string]string{alphaID: "1.1.0", betaID: "1.0.0"})
	expectNoErrors(t)
}

func TestObsidianReloadFlagLeavesClosedVaultClosed(t *testing.T) {
	s, vault := newObsidianSandbox(t, obsidianToml(alphaID, "1.0.0"))
	mustMise(t, s, vault, "install")
	reloadVault(t)
	waitLoaded(t, map[string]string{alphaID: "1.0.0"})

	closeVault(t)
	isOpen := func() bool {
		open, err := (&obsidian.Client{ConfigPath: obsidian.System().ConfigPath}).VaultOpen(vault)
		if err != nil {
			t.Fatal(err)
		}
		return open
	}
	if isOpen() {
		t.Fatal("obsidian.json still marks the vault open after closeVault")
	}
	writeFile(t, filepath.Join(vault, "mise.toml"), obsidianReloadToml(alphaID, "1.1.0"))
	out := mustMise(t, s, vault, "install")
	if strings.Contains(out, "Reloaded Obsidian") {
		t.Errorf("reloaded a closed vault:\n%s", out)
	}
	if !strings.Contains(out, "Reload Obsidian to pick up plugin changes.") {
		t.Errorf("install output lacks the usual reminder:\n%s", out)
	}
	time.Sleep(3 * time.Second)
	if isOpen() {
		t.Error("the sync opened the closed vault")
	}
	openVault(t)
	waitLoaded(t, map[string]string{alphaID: "1.1.0"})
}
