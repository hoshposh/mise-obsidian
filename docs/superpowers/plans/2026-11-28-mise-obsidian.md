# mise-managed Obsidian plugins Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** A mise Lua backend (`obsidian:<id>`, `obsidian:github:owner/repo`) that downloads Obsidian plugin releases into mise's store, plus a Go CLI (`obsidian-mise sync`) that copies the vault's resolved versions into `.obsidian/plugins/` — triggered by a `postinstall` hook in the vault's `mise.toml`.

**Architecture:** One repo. The Lua backend plugin lives at the repo root (mise installs plugins from a repo root) and only resolves/downloads. The Go CLI under `cli/` asks `mise ls --current --json` what the vault resolved, reads the vault's own TOML config and `mise.lock`, and reconciles `.obsidian/plugins/`, `community-plugins.json`, and `.obsidian/mise-managed.json`. End-to-end tests drive real mise in a sandbox against a local fixture HTTP server standing in for GitHub and the Obsidian registry.

**Tech Stack:** Lua 5.1 (mise's embedded vfox runtime, modules `http`, `json`, `file`, `checksum`); Go 1.26, stdlib + `github.com/pelletier/go-toml/v2`; GoReleaser; GitHub Actions; mise ≥ 2026.11.10.

**Spec:** `docs/superpowers/specs/2026-11-28-mise-obsidian-design.md` (spike evidence in `spike/NOTES.md`).

## Global Constraints

- Runs on Linux, macOS, Windows. Lua uses only mise built-ins (+ Lua `io` for one cache file) — no `cmd.exec`. Go is pure Go, no cgo.
- Minimum mise version: 2026.11.10 (verified).
- Release files are exactly `main.js`, `manifest.json` (both required) and `styles.css` (optional). Nothing else in a plugin folder is ever written or deleted — `data.json` especially.
- Never trust a plugin's `manifest.json` `version`; use it only for `id`. Versions come from mise.
- The CLI never downloads. It does not force mise offline.
- Hand-installed plugins (not in `mise-managed.json` and not declared) are never modified, disabled, or removed.
- A plugin is enabled (added to `community-plugins.json`) only when sync first installs it; a managed plugin absent from that list stays disabled.
- Managed record path `.obsidian/mise-managed.json`, schema `{"version":1,"plugins":{"<id>":{"tool":"obsidian:<x>","version":"<v>","files":{"main.js":"sha256:<hex>",...}}}}`.
- `mise.lock` required unless `--allow-no-lock`; every declared `obsidian:` tool must appear in it.
- Removal is decided from the vault's own TOML config files, never from absence in `mise ls` output.
- Names (provisional, author may rename before publishing): repo `mise-obsidian`, backend name `obsidian`, binary `obsidian-mise`, Go module `mise-obsidian/cli`.
- Test-only env overrides read by the Lua backend: `MISE_OBSIDIAN_REGISTRY_BASE` (default `https://raw.githubusercontent.com/obsidianmd/obsidian-releases/master`) and `MISE_OBSIDIAN_GITHUB_API` (default `https://api.github.com`).
- Commit messages: no `Co-Authored-By` or `Claude-Session` lines (author's global instruction).

## Review Focus

1. **Merge-conflicted or hand-broken JSON** (`community-plugins.json` or `mise-managed.json` after a `git pull` with `<<<<<<<` markers) → sync exits non-zero naming the file and changes nothing; it must not "repair" by overwriting. Test: Task 2.
2. **Vault reached through a symlink or differently-cased path** (macOS `/var` → `/private/var`; Windows drive-letter case) → `source.path` from mise still counts as "inside the vault". Test: Task 4.
3. **git `core.autocrlf=true` on a Windows machine** rewriting `main.js` line endings → false "changed outside mise" warning on every sync. Expected: the README's recommended `.gitattributes` (`.obsidian/plugins/** -text`) prevents it. Test: Task 10.
4. **Two declared tools resolving to the same plugin `id`** (e.g. `obsidian:dataview` and `obsidian:github:blacksmithgu/obsidian-dataview`) → sync errors naming both tools, changes nothing. Test: Task 5.
5. **Obsidian open during sync** may write its in-memory `community-plugins.json` back over ours. Expected: behavior verified by hand and documented in README. Check: Task 11, Step 5.

---

## File Structure

```
mise-obsidian/                      (repo root = this folder)
├── .gitignore                      spike/, dist/, cli/obsidian-mise
├── mise.toml                       dev tools: go, goreleaser
├── metadata.lua                    backend plugin metadata
├── hooks/
│   ├── backend_list_versions.lua
│   ├── backend_install.lua
│   └── backend_exec_env.lua
├── lib/
│   ├── github.lua                  HTTP to GitHub API: auth, pagination, error messages
│   ├── registry.lua                community-plugins(.json|-removed.json) lookup + 24h cache
│   └── releases.lua                pure: strip_v, to_versions, find_release, pick_assets
├── cli/
│   ├── go.mod                      module mise-obsidian/cli
│   ├── cmd/obsidian-mise/main.go   flags, output, exit codes
│   ├── internal/vault/             vault.go files.go enabled.go record.go (+ _test.go)
│   ├── internal/mise/              ls.go config.go lock.go (+ _test.go)
│   ├── internal/vaultsync/         sync.go remove.go (+ _test.go)
│   └── e2e/                        build tag e2e: sandbox_test.go fixture_test.go *_e2e_test.go
├── .goreleaser.yaml
├── .github/workflows/ci.yml
└── README.md
```

---

### Task 1: Repo scaffold and vault file primitives

**Files:**
- Create: `.gitignore`, `mise.toml`, `cli/go.mod`, `cli/internal/vault/vault.go`, `cli/internal/vault/files.go`
- Test: `cli/internal/vault/vault_test.go`, `cli/internal/vault/files_test.go`

**Interfaces:**
- Produces:
  - `type Vault struct{ Root string }` — `Root` absolute and symlink-evaluated
  - `var ErrNotVault = errors.New(...)`
  - `func Open(path string) (*Vault, error)` — wraps `ErrNotVault` when `<path>/.obsidian` isn't a directory; message includes the path
  - `func (v *Vault) PluginDir(id string) string` → `<Root>/.obsidian/plugins/<id>`
  - `var ReleaseFiles = []string{"main.js", "manifest.json", "styles.css"}`
  - `func HashFile(path string) (string, error)` → `"sha256:<lowercase hex>"`
  - `func CopyAtomic(src, dst string) error` — creates parent dirs, writes temp file in dst's dir, renames over dst
  - `func ReadManifestID(dir string) (string, error)` — `id` from `<dir>/manifest.json`; error if empty

- [ ] **Step 1: Init repo and tooling**

```bash
git init && git checkout -b main
printf 'spike/\ndist/\ncli/obsidian-mise\n' > .gitignore
printf '[tools]\ngo = "1.26"\n"aqua:goreleaser/goreleaser" = "latest"\n' > mise.toml
cd cli && go mod init mise-obsidian/cli
```

- [ ] **Step 2: Write failing tests**

```go
func TestOpenRejectsNonVault(t *testing.T)    // dir without .obsidian → errors.Is(err, ErrNotVault)
func TestOpenResolvesSymlink(t *testing.T)    // symlink → vault dir; v.Root == EvalSymlinks(real)
func TestHashFile(t *testing.T)               // "abc" → "sha256:ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
func TestCopyAtomicOverwritesAndCreatesDirs(t *testing.T) // dst in missing dir; second copy replaces content; no *.tmp left behind
func TestReadManifestID(t *testing.T)         // {"id":"dataview","version":"0.5.68"} → "dataview"; {"version":"1"} → error
```

- [ ] **Step 3: Run** `cd cli && go test ./internal/vault/` — Expected: FAIL (undefined: Open …)
- [ ] **Step 4: Implement** in `vault.go` / `files.go` (Go's `os.Rename` replaces existing files on Windows too).
- [ ] **Step 5: Run** `cd cli && go test ./internal/vault/` — Expected: PASS
- [ ] **Step 6: Commit** `git add -A && git commit -m "feat(cli): vault primitives: open, hash, atomic copy"`

---

### Task 2: Enabled list and managed record

**Files:**
- Create: `cli/internal/vault/enabled.go`, `cli/internal/vault/record.go`
- Test: `cli/internal/vault/enabled_test.go`, `cli/internal/vault/record_test.go`

**Interfaces:**
- Consumes: `Vault` (Task 1)
- Produces:
  - `func (v *Vault) LoadEnabled() ([]string, error)` — missing file → empty slice; invalid JSON → error naming `community-plugins.json`
  - `func (v *Vault) SaveEnabled(ids []string) error` — JSON array, 2-space indent, order preserved, atomic
  - `type RecordEntry struct { Tool string \`json:"tool"\`; Version string \`json:"version"\`; Files map[string]string \`json:"files"\` }`
  - `type Record struct { Version int \`json:"version"\`; Plugins map[string]RecordEntry \`json:"plugins"\` }`
  - `func (v *Vault) LoadRecord() (Record, error)` — missing → `Record{Version:1, Plugins:{}}`; invalid JSON or `version != 1` → error naming `mise-managed.json`
  - `func (v *Vault) SaveRecord(r Record) error` — 2-space indent, atomic

- [ ] **Step 1: Write failing tests**

```go
func TestLoadEnabledMissing(t *testing.T)        // → []string{}, nil
func TestEnabledRoundTripPreservesOrder(t *testing.T) // ["b","a"] saved → loaded ["b","a"]
func TestLoadEnabledConflictMarkers(t *testing.T) // file "<<<<<<< HEAD\n[\"a\"]\n=======\n..." → err contains "community-plugins.json"; file unchanged
func TestRecordRoundTrip(t *testing.T)           // entry {Tool:"obsidian:dataview",Version:"0.5.70",Files:{"main.js":"sha256:x"}}
func TestLoadRecordMissing(t *testing.T)         // → Version 1, empty Plugins
func TestLoadRecordConflictMarkers(t *testing.T) // → err contains "mise-managed.json"
func TestLoadRecordWrongVersion(t *testing.T)    // {"version":2,...} → error
```

- [ ] **Step 2: Run** `cd cli && go test ./internal/vault/` — Expected: FAIL
- [ ] **Step 3: Implement** using `CopyAtomic`'s temp+rename approach for writes.
- [ ] **Step 4: Run** — Expected: PASS
- [ ] **Step 5: Commit** `git add -A && git commit -m "feat(cli): enabled list and managed record"`

---

### Task 3: Vault mise config and lock parsing

**Files:**
- Create: `cli/internal/mise/config.go`, `cli/internal/mise/lock.go`
- Test: `cli/internal/mise/config_test.go`, `cli/internal/mise/lock_test.go`

**Interfaces:**
- Produces:
  - `func ConfigFiles(vaultRoot string) ([]string, error)` — existing files in the vault root only, matching `mise.toml`, `.mise.toml`, `mise.local.toml`, `.mise.local.toml`, `mise.*.toml`, `.mise.*.toml`
  - `func DeclaredTools(vaultRoot, backend string) (map[string]bool, error)` — keys of `[tools]` across `ConfigFiles` starting with `backend + ":"`; a TOML parse error names the file
  - `func LockedTools(vaultRoot string) (tools map[string]bool, exists bool, err error)` — keys of the `tools` table in `<vaultRoot>/mise.lock`

- [ ] **Step 1: `cd cli && go get github.com/pelletier/go-toml/v2`**
- [ ] **Step 2: Write failing tests**

```go
func TestDeclaredToolsFiltersBackend(t *testing.T)
// mise.toml: [tools] go="1.26", "obsidian:dataview"="latest",
//            "obsidian:github:TfTHacker/obsidian42-brat"={version="latest",prerelease=true}
// → {"obsidian:dataview":true, "obsidian:github:TfTHacker/obsidian42-brat":true}
func TestDeclaredToolsMergesLocalFile(t *testing.T) // mise.local.toml adds "obsidian:templater-obsidian"
func TestDeclaredToolsIgnoresParentDir(t *testing.T) // parent dir mise.toml with obsidian:x → not included
func TestDeclaredToolsBadTOML(t *testing.T)      // err contains "mise.toml"
func TestLockedTools(t *testing.T)
// mise.lock: lockfile_version = 4
//   [[tools."obsidian:github:TfTHacker/obsidian42-brat"]]
//   version = "2.2.0"
//   backend = "obsidian:github:TfTHacker/obsidian42-brat"
//   specifiers = ["latest"]
// → tools {"obsidian:github:TfTHacker/obsidian42-brat":true}, exists true
func TestLockedToolsMissing(t *testing.T)        // → exists false, nil error
```

- [ ] **Step 3: Run** `cd cli && go test ./internal/mise/` — Expected: FAIL
- [ ] **Step 4: Implement** (decode into `map[string]any`; the lock's tool values are arrays of tables).
- [ ] **Step 5: Run** — Expected: PASS
- [ ] **Step 6: Commit** `git add -A && git commit -m "feat(cli): parse vault mise config and lock"`

---

### Task 4: `mise ls` runner

**Files:**
- Create: `cli/internal/mise/ls.go`
- Test: `cli/internal/mise/ls_test.go`

**Interfaces:**
- Produces:
  - `type Source struct { Type string \`json:"type"\`; Path string \`json:"path"\` }`
  - `type ToolEntry struct { Version string \`json:"version"\`; RequestedVersion string \`json:"requested_version"\`; InstallPath string \`json:"install_path"\`; Source Source \`json:"source"\`; Installed bool \`json:"installed"\`; Active bool \`json:"active"\` }`
  - `type Runner interface { LsCurrent(ctx context.Context, dir string) (map[string][]ToolEntry, error) }`
  - `type ExecRunner struct{ Bin string }` — `Bin` defaults to `"mise"`; runs `<Bin> ls --current --json` with `cmd.Dir = dir`
  - `func ParseLs(stdout []byte) (map[string][]ToolEntry, error)`
  - `func SourceInDir(sourcePath, dir string) bool` — true when the source file's parent directory is `dir`, comparing `filepath.EvalSymlinks` results, case-insensitively on windows/darwin

- [ ] **Step 1: Write failing tests**

```go
func TestParseLs(t *testing.T) // the spike's JSON: {"obsidian:dataview":[{"version":"0.5.70","requested_version":"latest",
                               //  "install_path":"/x/installs/obsidian-dataview/0.5.70","source":{"type":"mise.toml","path":"/v/mise.toml"},
                               //  "installed":true,"active":true}]} → one entry, fields match
func TestParseLsEmptyObject(t *testing.T)   // "{}" → empty map, nil error
func TestExecRunnerUsesStdoutDespiteExitCode(t *testing.T) // Bin = test helper script printing `{}` to stdout, WARN to stderr, exit 1 → empty map, nil error
func TestExecRunnerInvalidJSONIncludesStderr(t *testing.T) // helper prints "boom" to stderr, nothing to stdout, exit 1 → err contains "boom"
func TestExecRunnerMissingBinary(t *testing.T) // Bin="definitely-not-mise" → err mentions "mise"
func TestSourceInDirSymlink(t *testing.T)   // dir reached via symlink → true
func TestSourceInDirParent(t *testing.T)    // source in parent dir → false
```

Use the `TestMain` + `os.Args[0]` re-exec pattern (env `FAKE_MISE_MODE`) for the helper binary so it works on Windows.

- [ ] **Step 2: Run** `cd cli && go test ./internal/mise/` — Expected: FAIL
- [ ] **Step 3: Implement.** Rule: if stdout parses as JSON, return it (mise prints resolution WARNs and may exit non-zero); otherwise return an error containing stderr.
- [ ] **Step 4: Run** — Expected: PASS
- [ ] **Step 5: Commit** `git add -A && git commit -m "feat(cli): mise ls runner"`

---

### Task 5: Sync — install, update, adopt, restore

**Files:**
- Create: `cli/internal/vaultsync/sync.go`
- Test: `cli/internal/vaultsync/sync_test.go`

**Interfaces:**
- Consumes: Tasks 1–4.
- Produces:
  - `type Options struct { Vault string; Backend string; DryRun bool; AllowNoLock bool }` — `Backend` default `"obsidian"`
  - `type Result struct { Lines []string; Warnings []string; Changed bool; Failed bool }` — `Lines` to stdout, `Warnings` to stderr, `Failed` = some plugin failed but others were processed
  - `func Run(ctx context.Context, m mise.Runner, opts Options) (Result, error)` — non-nil error = fatal; nothing written

Algorithm (order matters; nothing is written before step 4):
1. `vault.Open`; load enabled list and record (errors are fatal).
2. `declared := DeclaredTools`; `entries := m.LsCurrent(vault.Root)`; keep entries whose key is declared and whose `SourceInDir(Source.Path, Root)`; first such entry per key.
3. For each kept entry: not `Installed` → warning `! <tool>: not installed — run mise install`, skip. Else `id := ReadManifestID(InstallPath)`. Two tools with the same `id` → fatal `tools <a> and <b> both install plugin "<id>"`.
4. Per plugin, compare source files to disk:
   - folder has no release files and not in record → copy; append id to enabled list; line `+ <id> <version>`
   - in record, version differs → copy; delete files listed in record but absent from source; line `~ <id> <old> → <new>`
   - in record, same version, disk hashes ≠ record hashes (or files missing) → copy; warning `! <id>: files changed outside mise; restored <version>`
   - not in record but release files exist on disk → copy (keep enabled state as-is); line `+ <id> <version> (adopted hand-installed copy)`
   - otherwise unchanged → no output
   - update record entry `{Tool, Version, Files: hashes of copied files}`. Per-plugin errors → warning `! <id>: <err>`, `Failed = true`, continue.
5. Save enabled list (only if it changed) and record. `Changed = true` if any copy/removal happened.

- [ ] **Step 1: Write failing tests** with a fake `Runner` and temp dirs: a fake mise store dir per (tool, version) holding release files, a vault with `mise.toml` + `mise.lock` declaring the tools.

```go
func TestFreshInstallCopiesAndEnables(t *testing.T)   // Lines == ["+ dataview 0.5.70"]; enabled == ["dataview"]; record entry Version "0.5.70", Files["main.js"] == HashFile(src)
func TestUnchangedIsSilent(t *testing.T)              // second Run → Lines empty, Changed false
func TestVersionChange(t *testing.T)                  // 0.5.68 → 0.5.70: Lines == ["~ dataview 0.5.68 → 0.5.70"]
func TestUpdateDropsStylesNoLongerShipped(t *testing.T) // old had styles.css, new doesn't → styles.css deleted
func TestUserDisabledStaysDisabled(t *testing.T)      // remove "dataview" from enabled, change version → enabled still lacks it
func TestDataJSONUntouched(t *testing.T)              // data.json bytes identical after install and update
func TestHandInstalledUndeclaredUntouched(t *testing.T) // plugins/calendar/* not declared → bytes and enabled state unchanged
func TestAdoptHandInstalled(t *testing.T)             // plugins/dataview exists, not in record, not enabled → overwritten, Lines[0] has "(adopted", still not enabled
func TestRestoresFilesChangedOutsideMise(t *testing.T) // edit main.js → Warnings has "files changed outside mise; restored 0.5.70"; main.js matches source
func TestNotInstalledWarnsAndSkips(t *testing.T)      // Installed:false → warning contains "run mise install"; no folder created
func TestDuplicatePluginIDIsFatal(t *testing.T)       // two declared tools, both manifests id "dataview" → err names both tools; vault unchanged
func TestIgnoresEntriesFromOutsideVault(t *testing.T) // entry with Source.Path in parent dir → not installed
func TestPartialFailureContinues(t *testing.T)        // one store dir missing manifest.json → Failed true, other plugin installed
```

- [ ] **Step 2: Run** `cd cli && go test ./internal/vaultsync/` — Expected: FAIL
- [ ] **Step 3: Implement `Run`** per the algorithm (lock enforcement, removals, and dry run come in Task 6; leave hooks for them).
- [ ] **Step 4: Run** — Expected: PASS
- [ ] **Step 5: Commit** `git add -A && git commit -m "feat(cli): sync install/update/adopt/restore"`

---

### Task 6: Sync — lock enforcement, removals, dry run

**Files:**
- Create: `cli/internal/vaultsync/remove.go`
- Modify: `cli/internal/vaultsync/sync.go`
- Test: `cli/internal/vaultsync/remove_test.go`, additions to `sync_test.go`

**Interfaces:**
- Consumes: `Run`, `Options`, `Result` (Task 5); `LockedTools` (Task 3)
- Produces: same `Run` signature, with:
  - **Lock check** (fatal, before anything else is read from mise): unless `AllowNoLock`, missing `mise.lock` → error text exactly:
    ```
    <vault>/mise.lock not found.
    Without it, machines sharing this vault can resolve different plugin versions.
    Create it with:  touch mise.lock && mise install   (lockfiles must be enabled: mise settings set lockfile true)
    Single-machine vault? Re-run with --allow-no-lock.
    ```
    A declared tool missing from the lock → error `mise.lock has no entry for <tool> — run mise install and commit mise.lock`. (Skipped entirely with `AllowNoLock`.)
  - **Removals:** for each record id whose `Tool` is not in `declared`: delete only the files in its record entry; remove the folder if then empty; remove id from enabled list; delete the record entry; line `- <id>`. If those files' hashes differ from the record, also warning `! <id>: files changed outside mise; removed anyway`.
  - **Resolution guard:** a declared tool with no kept entry from `mise ls` → warning `! mise could not resolve <tool>; skipping removals this run`, and no removals happen in this run.
  - **Dry run:** compute the same Lines/Warnings, write nothing, append line `(dry run: no files changed)`.

- [ ] **Step 1: Write failing tests**

```go
func TestNoLockIsFatal(t *testing.T)            // err contains "mise.lock not found" and "--allow-no-lock"; vault unchanged
func TestAllowNoLock(t *testing.T)              // same vault, AllowNoLock → installs
func TestLockMissingToolIsFatal(t *testing.T)   // err contains "mise.lock has no entry for obsidian:templater-obsidian"
func TestRemoveDropped(t *testing.T)            // drop from mise.toml → Lines == ["- dataview"]; main.js/manifest.json gone; data.json kept; folder kept; not in enabled; not in record
func TestRemoveDeletesEmptyFolder(t *testing.T) // no data.json → folder gone
func TestRemoveChangedFilesWarns(t *testing.T)  // edited main.js then dropped → removed + warning "removed anyway"
func TestUnresolvedToolBlocksRemovals(t *testing.T) // runner omits declared tool A, tool B dropped from config → B still on disk; warning names A
func TestDryRunWritesNothing(t *testing.T)      // snapshot vault tree bytes before/after equal; last line "(dry run: no files changed)"
```

- [ ] **Step 2: Run** `cd cli && go test ./internal/vaultsync/` — Expected: FAIL
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run** `cd cli && go test ./...` — Expected: PASS
- [ ] **Step 5: Commit** `git add -A && git commit -m "feat(cli): lock enforcement, removals, dry run"`

---

### Task 7: CLI entry point

**Files:**
- Create: `cli/cmd/obsidian-mise/main.go`
- Test: `cli/cmd/obsidian-mise/main_test.go`

**Interfaces:**
- Consumes: `vaultsync.Run`, `mise.ExecRunner`
- Produces: `func run(args []string, stdout, stderr io.Writer, m mise.Runner) int` (testable); `main` calls it with `os.Args[1:]` and `mise.ExecRunner{}`; `var version = "dev"` set by ldflags.
  - `obsidian-mise sync [--vault PATH] [--dry-run] [--allow-no-lock] [--backend NAME]` — `--vault` default cwd, `--backend` default `obsidian`
  - `obsidian-mise --version` → `obsidian-mise <version>`
  - no/unknown subcommand → usage on stderr, exit 2
  - Lines → stdout, Warnings → stderr; fatal error → `error: <msg>` on stderr, exit 1; `Failed` → exit 1; else 0
  - if `Changed` and not dry run → final stdout line `Reload Obsidian to pick up plugin changes.`

- [ ] **Step 1: Write failing tests** (fake runner, temp vault)

```go
func TestVersionFlag(t *testing.T)        // ["--version"] → stdout "obsidian-mise dev\n", 0
func TestUnknownCommand(t *testing.T)     // ["frob"] → 2, stderr contains "usage"
func TestSyncNotVault(t *testing.T)       // --vault tmpdir → 1, stderr starts "error:" and contains tmpdir
func TestSyncPrintsReload(t *testing.T)   // fresh install → 0, last stdout line "Reload Obsidian to pick up plugin changes."
func TestSyncDryRunNoReload(t *testing.T) // --dry-run → no reload line
func TestSyncPartialFailureExit1(t *testing.T)
```

- [ ] **Step 2: Run** `cd cli && go test ./cmd/...` — Expected: FAIL
- [ ] **Step 3: Implement** with stdlib `flag.NewFlagSet`.
- [ ] **Step 4: Run** `cd cli && go test ./... && go vet ./...` — Expected: PASS, no vet output
- [ ] **Step 5: Commit** `git add -A && git commit -m "feat(cli): obsidian-mise entry point"`

---

### Task 8: Lua backend — e2e harness and version listing

**Files:**
- Create: `metadata.lua`, `hooks/backend_list_versions.lua`, `hooks/backend_exec_env.lua`, `lib/github.lua`, `lib/registry.lua`, `lib/releases.lua`
- Create: `cli/e2e/sandbox_test.go`, `cli/e2e/fixture_test.go`, `cli/e2e/versions_e2e_test.go` (all `//go:build e2e`)

**Interfaces:**
- Produces (Lua):
  - `metadata.lua`: `PLUGIN = { name = "obsidian", version = "0.1.0", description = ..., license = "MIT" }`
  - `releases.strip_v(tag) -> string` (single return value); `releases.to_versions(rels, want_pre) -> {{version=, created_at=}...}` oldest-first, drafts skipped, pre-releases only if `want_pre`; `releases.find_release(rels, version) -> rel|nil` matching `version` or `"v"..version`, includes pre-releases, skips drafts; `releases.pick_assets(rel) -> {name -> asset}` for the three release files
  - `github.releases(repo) -> rels` — `GET <API>/repos/<repo>/releases?per_page=100&page=N`, pages until <100 results (max 10); headers `User-Agent: mise-obsidian`, `Accept: application/vnd.github+json`, `Authorization: Bearer <GITHUB_TOKEN or GH_TOKEN>` when set; 403/429 → `error("GitHub API rate limit or access denied for <repo> (HTTP <code>). Set GITHUB_TOKEN to raise the limit.")`; 404 → `error("GitHub repo not found: <repo>")`
  - `registry.resolve_repo(tool) -> "owner/repo"` — `github:owner/repo` or any `/` → as-is; else look up `id` in `<REGISTRY_BASE>/community-plugins.json` (cached at `RUNTIME.cacheDirPath/community-plugins.json`, 24h TTL via a sidecar `community-plugins.fetched` containing `os.time()`); not found → check `community-plugins-removed.json`: `error('plugin "<id>" was removed from the Obsidian community directory: <reason>')`, else `error('plugin "<id>" not found in the Obsidian community directory; for GitHub-only plugins use obsidian:github:owner/repo')`
  - `BackendListVersions`: `want_pre = ctx.options.prerelease == true or == "true"`; returns `{ versions = releases.to_versions(...) }`
  - `BackendExecEnv`: `return { env_vars = {} }`
- Produces (Go e2e, used by Tasks 9–10):
  - `func newFixture(t *testing.T) *Fixture`; `(*Fixture).URL() string`; `AddPlugin(id, repo string)`; `RemovePlugin(id, reason string)`; `AddRelease(repo string, r Release)`; `RateLimit(repo string)`; `AuthHeaders() []string`
  - `type Release struct { Tag string; Prerelease, Draft bool; CreatedAt string; Files map[string]string; BadDigest bool }` — assets served at `<URL>/dl/<repo>/<tag>/<name>`, each with `digest: "sha256:<hex>"` (wrong hex when `BadDigest`)
  - `func newSandbox(t *testing.T, f *Fixture) *Sandbox` — skips if `mise` not on PATH; temp `MISE_DATA_DIR`/`MISE_CACHE_DIR`/`MISE_STATE_DIR`, empty `MISE_GLOBAL_CONFIG_FILE`, `MISE_CEILING_PATHS` and `MISE_TRUSTED_CONFIG_PATHS` = sandbox root, `MISE_OBSIDIAN_*` → fixture, `GITHUB_TOKEN=""`; runs `mise plugins link obsidian <repo root>`
  - `(*Sandbox).NewVault(name, miseToml string) string` (creates `.obsidian/`); `(*Sandbox).Mise(dir string, args ...string) (stdout, stderr string, err error)`; `(*Sandbox).SetEnv(k, v string)`

- [ ] **Step 1: Write failing e2e tests** (fixture: plugin `dataview` → `blacksmithgu/obsidian-dataview` with releases `0.5.68`, `0.5.70`; repo `TfTHacker/obsidian42-brat` with `2.2.0` and pre-release `2.3.0-beta.1`, plus a draft `9.9.9`)

```go
func TestLsRemoteCommunityPlugin(t *testing.T) // `mise ls-remote obsidian:dataview` → lines "0.5.68","0.5.70" in that order
func TestLsRemoteGithubSkipsPreAndDraft(t *testing.T) // obsidian:github:TfTHacker/obsidian42-brat → ["2.2.0"]
func TestPrereleaseOption(t *testing.T)        // vault with {version="latest",prerelease=true}: `mise ls --current` shows 2.3.0-beta.1; vault without → 2.2.0
func TestUnknownPlugin(t *testing.T)           // obsidian:nope → stderr contains "not found in the Obsidian community directory"
func TestRemovedPlugin(t *testing.T)           // RemovePlugin("gone","malware") → stderr contains "was removed" and "malware"
func TestRateLimitMessage(t *testing.T)        // RateLimit(repo) → stderr contains "Set GITHUB_TOKEN"
func TestSendsToken(t *testing.T)              // SetEnv("GITHUB_TOKEN","t0k") → AuthHeaders() contains "Bearer t0k"
func TestNoReleaseDateWarning(t *testing.T)    // stderr of `mise install` lacks "has no release date"
```

- [ ] **Step 2: Run** `cd cli && go test -tags e2e ./e2e/ -run 'Ls|Prerelease|Unknown|Removed|RateLimit|Token'` — Expected: FAIL
- [ ] **Step 3: Implement the Lua files.** Wrap `gsub` in parentheses. Use `json.decode` inside `pcall` for API bodies.
- [ ] **Step 4: Run** same command — Expected: PASS
- [ ] **Step 5: Commit** `git add -A && git commit -m "feat(backend): list Obsidian plugin versions + e2e harness"`

---

### Task 9: Lua backend — install

**Files:**
- Create: `hooks/backend_install.lua`
- Test: `cli/e2e/install_e2e_test.go`

**Interfaces:**
- Consumes: `registry.resolve_repo`, `github.releases`, `releases.find_release`, `releases.pick_assets` (Task 8)
- Produces: `BackendInstall(ctx)` — downloads release files to `ctx.install_path` with `http.download_file`; if asset has `digest` → `checksum.verify(path, digest)`; missing `main.js` or `manifest.json` → `error("release <version> of <repo> has no main.js/manifest.json")`; release not found → `error("release <version> not found in <repo>")`; returns `{}`. Writes nothing outside `install_path`.

- [ ] **Step 1: Write failing e2e tests**

```go
func TestInstallDownloadsReleaseFiles(t *testing.T) // `mise install obsidian:dataview@0.5.70` → `mise where` dir has main.js, manifest.json, styles.css with fixture bytes
func TestInstallWithoutStyles(t *testing.T)        // release lacking styles.css → succeeds, no styles.css
func TestInstallMissingMainJS(t *testing.T)        // → error contains "has no main.js/manifest.json"
func TestInstallBadDigest(t *testing.T)            // BadDigest → install fails
func TestInstallPinnedPrerelease(t *testing.T)     // "2.3.0-beta.1" pinned without prerelease option → installs
func TestInstallTouchesNoVault(t *testing.T)       // vault .obsidian/ empty after `mise install` with no postinstall hook
```

- [ ] **Step 2: Run** `cd cli && go test -tags e2e ./e2e/ -run Install` — Expected: FAIL
- [ ] **Step 3: Implement `hooks/backend_install.lua`**
- [ ] **Step 4: Run** `cd cli && go test -tags e2e ./e2e/` — Expected: PASS
- [ ] **Step 5: Commit** `git add -A && git commit -m "feat(backend): install plugin release files"`

---

### Task 10: End-to-end — hook, vaults, two machines

**Files:**
- Test: `cli/e2e/sync_e2e_test.go`
- Modify: `cli/e2e/sandbox_test.go` (build `obsidian-mise` once in `TestMain` into a temp bin dir prepended to the sandbox `PATH`; add `MISE_LOCKFILE=1`)

**Interfaces:**
- Consumes: Fixture/Sandbox (Task 8), binary from Task 7.
- Vault `mise.toml` under test (the README snippet, minus the `github:` CLI tool line):
  ```toml
  [tools]
  "obsidian:dataview" = "latest"
  [hooks]
  postinstall = "obsidian-mise sync --vault {{config_root}}"
  ```

- [ ] **Step 1: Write failing tests**

```go
func TestInstallSyncsViaHook(t *testing.T)       // touch mise.lock; `mise install` → .obsidian/plugins/dataview/main.js == fixture 0.5.70 bytes; enabled ["dataview"]; mise.lock has obsidian:dataview
func TestTwoVaultsDifferentPins(t *testing.T)    // vault A latest, vault B "0.5.68" → main.js hashes match the respective fixture releases
func TestSecondVaultSameVersionStillSyncs(t *testing.T) // A installs; B (same version) `mise install` → B synced (the spike's failure case)
func TestUseSyncs(t *testing.T)                  // `mise use obsidian:dataview@0.5.68` → vault has 0.5.68 bytes
func TestDropFromConfigRemoves(t *testing.T)     // delete tool line, `mise install` → main.js gone
func TestNoLockFailsHook(t *testing.T)           // no mise.lock → `mise install` output contains "mise.lock not found"
func TestTwoMachinesViaGit(t *testing.T)
// two Sandboxes (separate mise dirs) = machines A and B; vault is a git repo with README's .gitattributes
// (".obsidian/plugins/** -text"); A: install, commit all; B: clone with core.autocrlf=true, `mise install`
// → B's sync stdout/stderr have no "changed outside mise"; plugin hashes equal A's; `git status --porcelain` on B empty.
// Then fixture adds 0.5.71; A: `mise up`, commit; B: pull, `mise install` → B has 0.5.71 bytes, still no warnings.
```

- [ ] **Step 2: Run** `cd cli && go test -tags e2e ./e2e/ -run 'Sync|Vault|Use|Drop|Lock|Machines'` — Expected: FAIL (until harness builds the binary) then individual failures point at real gaps
- [ ] **Step 3: Fix whatever the tests expose** in Lua or Go (each fix with its own unit test in the owning package if it's a Go logic bug).
- [ ] **Step 4: Run** `cd cli && go test ./... && go test -tags e2e ./e2e/` — Expected: PASS
- [ ] **Step 5: Commit** `git add -A && git commit -m "test(e2e): hook-driven sync across vaults and machines"`

---

### Task 11: Release, CI, README

**Files:**
- Create: `.goreleaser.yaml`, `.github/workflows/ci.yml`, `README.md`, `LICENSE` (MIT)

**Interfaces:**
- Consumes: everything above.
- Produces:
  - GoReleaser: `project_name: obsidian-mise`, build dir `cli`, main `./cmd/obsidian-mise`, `CGO_ENABLED=0`, goos linux/darwin/windows × goarch amd64/arm64, ldflags `-X main.version={{.Version}}`, archives `obsidian-mise_{{.Version}}_{{.Os}}_{{.Arch}}` (tar.gz; zip on windows), checksums file.
  - CI (push + PR): job `unit` on ubuntu/macos/windows: `go test ./...` and `go vet ./...` in `cli/`; job `e2e` on the same three OSes using `jdx/mise-action` (mise ≥ 2026.11.10): `go test -tags e2e ./e2e/`. Tag push `v*` → GoReleaser release job.
  - README sections: what it is; one-time setup (`mise plugins install obsidian https://github.com/hoshposh/mise-obsidian`, `mise settings set lockfile true`); the vault `mise.toml` snippet from the spec with `"github:hoshposh/mise-obsidian" = "latest"` and `postinstall = "obsidian-mise sync --vault {{config_root}}"`; `touch mise.lock`; daily commands (`mise install` always syncs; `mise up` syncs only when it installed something — follow with `mise install`); BRAT-style plugins and `prerelease = true`; multi-machine git: commit `mise.toml`, `mise.lock`, `.obsidian/mise-managed.json`, `.obsidian/plugins/<id>/` release files, plus `.gitattributes` line `.obsidian/plugins/** -text`; `data.json` is your choice; notes: `GITHUB_TOKEN`, `mise install` also installs global tools, reload Obsidian after sync, minimum mise version, mobile gets files via your vault sync.

- [ ] **Step 1: Write the three files and LICENSE**
- [ ] **Step 2: Verify GoReleaser config** `goreleaser check && goreleaser build --snapshot --clean` — Expected: 6 binaries under `dist/`
- [ ] **Step 3: Verify workflow syntax** by pushing to a branch on the author's GitHub (ask the author first — this publishes) — Expected: `unit` and `e2e` green on all three OSes
- [ ] **Step 4: Verify the published-CLI path by hand after the first tagged release:** a fresh vault using the README snippet *with* the `github:hoshposh/mise-obsidian` line, `mise install` → hook finds `obsidian-mise` on PATH and syncs. If the hook can't find it, change the README snippet to `postinstall = "mise x -- obsidian-mise sync --vault {{config_root}}"` and re-verify.
- [ ] **Step 5: Verify Obsidian-open behavior by hand:** open a test vault in Obsidian, run `obsidian-mise sync` adding a plugin, then change any setting in Obsidian and quit; check whether `community-plugins.json` still lists the new plugin. Write the result into the README's reload note ("reload is enough" or "close the vault before syncing").
- [ ] **Step 6: Commit** `git add -A && git commit -m "chore: release config, CI, README"`
