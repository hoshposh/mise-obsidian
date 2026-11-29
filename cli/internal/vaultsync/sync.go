// Package vaultsync copies Obsidian plugin files from mise's install store
// into a vault and keeps the vault's managed-plugin record up to date.
package vaultsync

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/hoshposh/mise-obsidian/cli/internal/mise"
	"github.com/hoshposh/mise-obsidian/cli/internal/vault"
)

// Options configures a sync run.
type Options struct {
	Vault       string
	Backend     string // defaults to "obsidian"
	DryRun      bool   // plan and report, but write nothing
	AllowNoLock bool   // do not require mise.lock to exist or cover the declared tools

	// InstalledTools is MISE_INSTALLED_TOOLS when sync runs as a mise
	// postinstall hook (non-nil, even if empty), and nil otherwise. mise runs
	// the hook before it writes the config and mise.lock, so in hook mode the
	// lock need not cover the declared tools yet, and a declared tool listed
	// here is synced at this version instead of what `mise ls` resolves.
	InstalledTools []mise.InstalledTool
}

// Result is the outcome of a sync run. Lines go to stdout, Warnings to stderr.
// Failed means some plugin failed while others were still processed.
type Result struct {
	Lines    []string
	Warnings []string
	Changed  bool
	Failed   bool
}

type actionKind int

const (
	actInstall actionKind = iota // new plugin: copy and enable
	actUpdate                    // recorded plugin, version changed
	actRestore                   // recorded plugin, files differ from record
	actAdopt                     // unrecorded plugin with release files on disk
	actRetag                     // recorded plugin unchanged, but declared under a different tool key
	actForget                    // recorded plugin whose folder is a link: drop it from the record only
)

// action is one planned change to a single plugin folder.
type action struct {
	kind       actionKind
	tool       string
	id         string
	srcDir     string
	version    string
	oldVersion string // actUpdate only
}

// Run syncs the declared plugins into the vault. A non-nil error is fatal.
// Errors from checking, loading and planning come before any write, so nothing
// was written; an error saving community-plugins.json or mise-managed.json
// comes after plugin files were already copied or removed, and the Result
// lists those changes. Per-plugin problems are reported in the Result.
func Run(ctx context.Context, m mise.Runner, opts Options) (Result, error) {
	backend := opts.Backend
	if backend == "" {
		backend = "obsidian"
	}

	v, err := vault.Open(opts.Vault)
	if err != nil {
		return Result{}, err
	}
	if !opts.AllowNoLock {
		if err := checkLock(v, backend, opts.InstalledTools == nil); err != nil {
			return Result{}, err
		}
	}
	enabled, err := v.LoadEnabled()
	if err != nil {
		return Result{}, err
	}
	record, err := v.LoadRecord()
	if err != nil {
		return Result{}, err
	}

	var res Result
	actions, removals, err := plan(ctx, m, v, backend, record, hookEntries(opts.InstalledTools), &res)
	if err != nil {
		return Result{}, err
	}

	// Apply phase: the first write happens here. A dry run walks the same
	// steps, assuming each succeeds, and writes nothing.
	dry := opts.DryRun
	enabledChanged := false
	recordChanged := false
	for _, a := range actions {
		if a.kind == actRetag {
			// Keep the record's tool key current without touching any files.
			if !dry {
				entry := record.Plugins[a.id]
				entry.Tool = a.tool
				record.Plugins[a.id] = entry
				recordChanged = true
			}
			continue
		}
		if a.kind == actForget {
			if !dry {
				delete(record.Plugins, a.id)
				recordChanged = true
			}
			continue
		}
		if !dry {
			entry, err := apply(v, a, record)
			if err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("! %s: %v", a.id, err))
				res.Failed = true
				continue
			}
			record.Plugins[a.id] = entry
			recordChanged = true
		}
		res.Changed = true
		switch a.kind {
		case actInstall:
			res.Lines = append(res.Lines, fmt.Sprintf("+ %s %s", a.id, a.version))
			if !slices.Contains(enabled, a.id) {
				enabled = append(enabled, a.id)
				enabledChanged = true
			}
		case actUpdate:
			res.Lines = append(res.Lines, fmt.Sprintf("~ %s %s → %s", a.id, a.oldVersion, a.version))
		case actRestore:
			res.Warnings = append(res.Warnings,
				fmt.Sprintf("! %s: files changed outside mise; restored %s", a.id, a.version))
		case actAdopt:
			res.Lines = append(res.Lines,
				fmt.Sprintf("+ %s %s (adopted hand-installed copy)", a.id, a.version))
		}
	}

	// Removals come after installs and updates.
	for _, r := range removals {
		if r.forget {
			if !dry {
				delete(record.Plugins, r.id)
				recordChanged = true
			}
			continue
		}
		if !dry {
			if err := r.execute(v); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("! %s: %v", r.id, err))
				res.Failed = true
				continue
			}
			delete(record.Plugins, r.id)
			recordChanged = true
			if i := slices.Index(enabled, r.id); i >= 0 {
				enabled = slices.Delete(enabled, i, i+1)
				enabledChanged = true
			}
		}
		res.Changed = true
		res.Lines = append(res.Lines, "- "+r.id)
		if r.modified {
			res.Warnings = append(res.Warnings,
				fmt.Sprintf("! %s: files changed outside mise; removed anyway", r.id))
		}
	}

	if dry {
		res.Lines = append(res.Lines, "(dry run: no files changed)")
		return res, nil
	}

	// Enabled list first: if the record save then fails, the next run adopts
	// the files instead of leaving a plugin that was never enabled.
	if enabledChanged {
		if err := v.SaveEnabled(enabled); err != nil {
			return res, err
		}
	}
	if recordChanged {
		if err := v.SaveRecord(record); err != nil {
			return res, err
		}
	}
	return res, nil
}

// checkLock requires mise.lock to exist and, when coverage is set, to list
// every backend tool declared in the vault's shared config. Tools in
// mise.local.toml are not written to mise.lock by mise, so only mise.toml and
// .mise.toml count.
func checkLock(v *vault.Vault, backend string, coverage bool) error {
	locked, exists, err := mise.LockedTools(v.Root)
	if err != nil {
		return err
	}
	if !exists {
		return fmt.Errorf("%s not found.\n"+
			"Without it, machines sharing this vault can resolve different plugin versions.\n"+
			"Create it with:  touch mise.lock && mise install   (lockfiles must be enabled: mise settings set lockfile true)\n"+
			"Single-machine vault? Re-run with --allow-no-lock.", filepath.Join(v.Root, "mise.lock"))
	}
	if !coverage {
		return nil
	}
	all, err := mise.ConfigFiles(v.Root)
	if err != nil {
		return err
	}
	var shared []string
	for _, f := range all {
		if base := filepath.Base(f); base == "mise.toml" || base == ".mise.toml" {
			shared = append(shared, f)
		}
	}
	declared, err := mise.DeclaredToolsIn(shared, backend)
	if err != nil {
		return err
	}
	for _, tool := range sortedKeys(declared) {
		if !locked[tool] {
			return fmt.Errorf("mise.lock has no entry for %s — run mise install and commit mise.lock"+
				" (lockfiles must be enabled: mise settings set lockfile true)", tool)
		}
	}
	return nil
}

// hookEntries turns MISE_INSTALLED_TOOLS into installed entries by tool name.
// As with `mise ls`, the first entry for a name wins.
func hookEntries(installed []mise.InstalledTool) map[string]mise.ToolEntry {
	entries := map[string]mise.ToolEntry{}
	for _, t := range installed {
		if _, seen := entries[t.Name]; !seen {
			entries[t.Name] = mise.ToolEntry{Version: t.Version, InstallPath: t.InstallPath, Installed: true, Active: true}
		}
	}
	return entries
}

func sortedKeys(set map[string]bool) []string {
	keys := make([]string, 0, len(set))
	for k := range set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// plan resolves the declared tools and decides, without writing anything,
// what to do for each plugin, and which recorded plugins to remove. Problems
// with individual tools are appended to res as warnings; a duplicate plugin
// id is fatal. If any declared tool is unresolved or not installed, or mise
// reports a backend tool from a config file in the vault that obsidian-mise
// does not read, nothing is removed.
// A declared tool in hookInstalled uses that entry instead of what mise resolved.
func plan(ctx context.Context, m mise.Runner, v *vault.Vault, backend string, record vault.Record, hookInstalled map[string]mise.ToolEntry, res *Result) ([]action, []removal, error) {
	files, err := mise.ConfigFiles(v.Root)
	if err != nil {
		return nil, nil, err
	}
	declared, err := mise.DeclaredToolsIn(files, backend)
	if err != nil {
		return nil, nil, err
	}
	entries, err := m.LsCurrent(ctx, v.Root)
	if err != nil {
		return nil, nil, err
	}
	unread := warnUnreadSources(entries, v.Root, backend, files, res)

	var actions []action
	toolByID := map[string]string{}
	unresolved, blocked := false, false // blocked: a declared tool is not installed or has an unknown plugin id
	for _, tool := range sortedKeys(declared) {
		entry, ok := firstInVault(entries[tool], v.Root)
		if hooked, inHook := hookInstalled[tool]; inHook {
			entry, ok = hooked, true
		}
		if !ok {
			res.Warnings = append(res.Warnings,
				fmt.Sprintf("! mise could not resolve %s; skipping removals this run", tool))
			unresolved = true
			continue
		}
		if !entry.Installed {
			res.Warnings = append(res.Warnings, fmt.Sprintf("! %s: not installed — run mise install", tool))
			blocked = true
			continue
		}
		id, err := vault.ReadManifestID(entry.InstallPath)
		if err == nil {
			err = checkPluginID(id)
		}
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("! %s: %v", tool, err))
			res.Failed = true
			blocked = true // plugin id unknown: cannot tell which record entry it maps to
			continue
		}
		if other, dup := toolByID[id]; dup {
			return nil, nil, fmt.Errorf("tools %s and %s both install plugin %q", other, tool, id)
		}
		toolByID[id] = tool

		// A linked folder points outside the vault's control (often a plugin's
		// development repo): never write, or read hashes, through it.
		target, linked, err := v.PluginLink(id)
		if err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("! %s: %v", id, err))
			res.Failed = true
			continue
		}
		if linked {
			res.Warnings = append(res.Warnings,
				linkWarning(id, target, "not touching it (remove the link to let mise manage it)"))
			if _, recorded := record.Plugins[id]; recorded {
				actions = append(actions, action{kind: actForget, tool: tool, id: id})
			}
			continue
		}

		a := action{tool: tool, id: id, srcDir: entry.InstallPath, version: entry.Version}
		if !decide(v, record, &a) {
			continue
		}
		actions = append(actions, a)
	}
	if unresolved || blocked || unread {
		if !unresolved && !unread {
			res.Warnings = append(res.Warnings,
				"! skipping removals this run until all declared plugins are installed")
		}
		return actions, nil, nil
	}
	return actions, planRemovals(v, record, backend, declared, toolByID, res), nil
}

// warnUnreadSources warns about each backend tool that mise reports from a
// config file inside the vault tree other than the files obsidian-mise reads
// (such as .config/mise.toml), and reports whether there was any. Removal is
// decided from the files read, so such a tool would look undeclared.
func warnUnreadSources(entries map[string][]mise.ToolEntry, vaultRoot, backend string, files []string, res *Result) bool {
	tools := make([]string, 0, len(entries))
	for tool := range entries {
		if strings.HasPrefix(tool, backend+":") {
			tools = append(tools, tool)
		}
	}
	sort.Strings(tools)
	found := false
	for _, tool := range tools {
		for _, e := range entries[tool] {
			if e.Source.Path == "" {
				continue
			}
			rel, inVault := mise.SourceUnderDir(e.Source.Path, vaultRoot)
			if !inVault || slices.ContainsFunc(files, func(f string) bool { return mise.SamePath(f, e.Source.Path) }) {
				continue
			}
			res.Warnings = append(res.Warnings, fmt.Sprintf(
				"! %s is declared in %s, which obsidian-mise does not read; skipping removals this run", tool, rel))
			found = true
			break
		}
	}
	return found
}

// firstInVault returns the first entry whose config source lives in vaultRoot.
func firstInVault(entries []mise.ToolEntry, vaultRoot string) (mise.ToolEntry, bool) {
	for _, e := range entries {
		if mise.SourceInDir(e.Source.Path, vaultRoot) {
			return e, true
		}
	}
	return mise.ToolEntry{}, false
}

// linkWarning reports that the plugin folder for id is a link to target
// (omitted if unknown), followed by what sync does about it.
func linkWarning(id, target, what string) string {
	to := ""
	if target != "" {
		to = " to " + target
	}
	return fmt.Sprintf("! %s: .obsidian/plugins/%s is a symlink%s; %s", id, id, to, what)
}

// refuseLink returns an error if the plugin folder for id is a link, or its
// type cannot be checked. Plan skips linked folders already; this guards the
// writes themselves.
func refuseLink(v *vault.Vault, id string) error {
	_, linked, err := v.PluginLink(id)
	if err != nil {
		return err
	}
	if linked {
		return fmt.Errorf(".obsidian/plugins/%s is a symlink; not writing through it", id)
	}
	return nil
}

// checkPluginID rejects ids that are not a single safe path component, since
// the id names the plugin folder inside the vault.
func checkPluginID(id string) error {
	if id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/\\\x00") {
		return fmt.Errorf("unsafe plugin id %q in manifest.json", id)
	}
	return nil
}

// decide sets a.kind and reports whether the plugin needs any change.
func decide(v *vault.Vault, record vault.Record, a *action) bool {
	dir := v.PluginDir(a.id)
	rec, recorded := record.Plugins[a.id]
	if recorded {
		if rec.Version != a.version {
			a.kind, a.oldVersion = actUpdate, rec.Version
			return true
		}
		if matchesRecord(dir, rec) {
			if rec.Tool == a.tool {
				return false
			}
			a.kind = actRetag
			return true
		}
		a.kind = actRestore
		return true
	}
	if hasReleaseFiles(dir) {
		a.kind = actAdopt
	} else {
		a.kind = actInstall
	}
	return true
}

// matchesRecord reports whether every file in the record exists in dir with
// the recorded hash. Names that are not release files never match.
func matchesRecord(dir string, rec vault.RecordEntry) bool {
	for name, want := range rec.Files {
		if !slices.Contains(vault.ReleaseFiles, name) {
			return false
		}
		got, err := vault.HashFile(filepath.Join(dir, name))
		if err != nil || got != want {
			return false
		}
	}
	return true
}

// hasReleaseFiles reports whether dir holds main.js or manifest.json.
func hasReleaseFiles(dir string) bool {
	return exists(filepath.Join(dir, "main.js")) || exists(filepath.Join(dir, "manifest.json"))
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// apply copies a's release files into the vault, removes recorded files the
// new version no longer ships, and returns the new record entry.
func apply(v *vault.Vault, a action, record vault.Record) (vault.RecordEntry, error) {
	shipped := map[string]bool{}
	for _, name := range vault.ReleaseFiles {
		if exists(filepath.Join(a.srcDir, name)) {
			shipped[name] = true
		}
	}
	// Validate before writing anything so a broken store entry changes nothing.
	for _, name := range []string{"main.js", "manifest.json"} {
		if !shipped[name] {
			return vault.RecordEntry{}, fmt.Errorf("%s missing from %s", name, a.srcDir)
		}
	}

	if err := refuseLink(v, a.id); err != nil {
		return vault.RecordEntry{}, err
	}
	dir := v.PluginDir(a.id)
	files := map[string]string{}
	for _, name := range vault.ReleaseFiles {
		if !shipped[name] {
			continue
		}
		dst := filepath.Join(dir, name)
		if err := vault.CopyAtomic(filepath.Join(a.srcDir, name), dst); err != nil {
			return vault.RecordEntry{}, err
		}
		hash, err := vault.HashFile(dst)
		if err != nil {
			return vault.RecordEntry{}, err
		}
		files[name] = hash
	}

	if a.kind == actUpdate {
		// Only release-file names are ever deleted, whatever the record says.
		for _, name := range vault.ReleaseFiles {
			if _, was := record.Plugins[a.id].Files[name]; !was || shipped[name] {
				continue
			}
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return vault.RecordEntry{}, err
			}
		}
	}
	return vault.RecordEntry{Tool: a.tool, Version: a.version, Files: files}, nil
}
