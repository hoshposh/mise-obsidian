package vaultsync

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/hoshposh/mise-obsidian/cli/internal/mise"
)

// hookSync runs sync as the mise postinstall hook does, with installed set
// from MISE_INSTALLED_TOOLS.
func (e *testEnv) hookSync(installed ...mise.InstalledTool) (Result, error) {
	e.t.Helper()
	if installed == nil {
		installed = []mise.InstalledTool{}
	}
	return Run(context.Background(), e.run, Options{Vault: e.root, InstalledTools: installed})
}

func TestHookModeSkipsLockCoverage(t *testing.T) {
	e := newEnv(t, dv)
	dir := e.install(dv, "dataview", "dataview", "0.5.70", false)
	// mise writes mise.lock only after the hook has run.
	writeFile(t, filepath.Join(e.root, "mise.lock"), "")
	res, err := e.hookSync(mise.InstalledTool{Name: dv, Version: "0.5.70", InstallPath: dir})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"+ dataview 0.5.70"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
}

func TestHookModeStillRequiresLock(t *testing.T) {
	e := newEnv(t, dv)
	dir := e.install(dv, "dataview", "dataview", "0.5.70", false)
	if err := os.Remove(filepath.Join(e.root, "mise.lock")); err != nil {
		t.Fatal(err)
	}
	_, err := e.hookSync(mise.InstalledTool{Name: dv, Version: "0.5.70", InstallPath: dir})
	if err == nil || !strings.Contains(err.Error(), "mise.lock not found") {
		t.Fatalf("err = %v, want mise.lock not found", err)
	}
	if exists(filepath.Join(e.root, ".obsidian", "plugins")) {
		t.Fatal("vault was modified")
	}
}

func TestHookModeUsesInstalledVersion(t *testing.T) {
	e := newEnv(t, dv)
	newDir := e.install(dv, "dataview", "dataview", "0.5.70", false)
	// During the hook, mise ls still resolves the old version from the old
	// config and lock.
	e.install(dv, "dataview", "dataview", "0.5.68", false)
	e.mustSync()
	res, err := e.hookSync(mise.InstalledTool{Name: dv, Version: "0.5.70", InstallPath: newDir})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"~ dataview 0.5.68 → 0.5.70"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
	if got := readFile(t, e.pluginFile("dataview", "main.js")); got != "main dataview 0.5.70" {
		t.Fatalf("main.js = %q", got)
	}
	if got := e.record().Plugins["dataview"].Version; got != "0.5.70" {
		t.Fatalf("recorded version = %q", got)
	}
}

func TestHookModeResolvesToolMiseLsMissed(t *testing.T) {
	e := newEnv(t, dv)
	dir := e.install(dv, "dataview", "dataview", "0.5.70", false)
	delete(e.run.tools, dv)
	res, err := e.hookSync(mise.InstalledTool{Name: dv, Version: "0.5.70", InstallPath: dir})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"+ dataview 0.5.70"}; !reflect.DeepEqual(res.Lines, want) || len(res.Warnings) != 0 {
		t.Fatalf("Lines = %q, Warnings = %q, want %q and no warnings", res.Lines, res.Warnings, want)
	}
}

func TestHookModeIgnoresUndeclaredInstalledTool(t *testing.T) {
	e := newEnv(t, dv)
	e.install(dv, "dataview", "dataview", "0.5.70", false)
	cal := "obsidian:calendar"
	calDir := e.install(cal, "calendar", "calendar", "1.0.0", false)
	delete(e.run.tools, cal)
	// e.g. a tool from the global config, or `mise use` of a new plugin
	// before mise has written it to the vault's mise.toml.
	res, err := e.hookSync(mise.InstalledTool{Name: cal, Version: "1.0.0", InstallPath: calDir})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"+ dataview 0.5.70"}; !reflect.DeepEqual(res.Lines, want) {
		t.Fatalf("Lines = %q, want %q", res.Lines, want)
	}
	if exists(e.pluginFile("calendar", "main.js")) {
		t.Fatal("undeclared tool was synced")
	}
}
