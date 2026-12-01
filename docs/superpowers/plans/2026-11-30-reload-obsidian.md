# `obsidian-mise sync --reload-obsidian` Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** An opt-in `--reload-obsidian` flag that, after a sync that changed plugins, reloads the vault's already-open Obsidian window without saving (Linux only), so syncing with the vault open becomes safe.

**Architecture:** A new `cli/internal/obsidian` package wraps Obsidian's CLI: dial its socket, read `obsidian.json` to confirm the vault is open, look the vault's name up with `obsidian vaults verbose`, then run `obsidian vault=<name> command id=app:reload`. `cmd/obsidian-mise` calls it after `vaultsync.Run`; `vaultsync` is unchanged. The Obsidian e2e suite (opt-in, build tags `e2e obsidian`) proves it against the running app.

**Tech Stack:** Go 1.26 stdlib only; Obsidian ≥ 1.15 desktop CLI on Linux; existing e2e harness.

**Spec:** `docs/superpowers/specs/2026-11-30-reload-obsidian-design.md`

## Global Constraints

- Linux only: on any other `runtime.GOOS`, make no Obsidian calls and print exactly `! --reload-obsidian is only supported on Linux; reload Obsidian yourself` to stderr, plus the usual reminder.
- Never launch Obsidian: never exec `obsidian` unless a Unix-socket dial to the CLI socket succeeds. Socket path: `$XDG_RUNTIME_DIR/.obsidian-cli.sock`, else `<home>/.obsidian-cli.sock`.
- Never open a closed vault: never exec any `obsidian vault=…` call unless `obsidian.json` (`$XDG_CONFIG_HOME/obsidian/obsidian.json`, else `<home>/.config/obsidian/obsidian.json`) has an entry whose `path` equals the vault root (symlink-resolved, cleaned) with `"open": true`.
- The reload is exactly `obsidian vault=<name> command id=app:reload`, run with working directory `os.TempDir()`, argv passed directly (no shell).
- Only reload when `res.Changed && !opts.DryRun && err == nil` (a `Failed` run that changed plugins still reloads).
- The reload step never changes the exit code.
- Output: success → stdout `Reloaded Obsidian (vault <name>).` instead of `Reload Obsidian to pick up plugin changes.`; Obsidian not running or vault not open → only the usual reminder; any other failure → stderr `! could not reload Obsidian: <reason>; reload it yourself` plus the reminder.
- `cli/internal/vaultsync` is not modified.
- Commit messages: no `Co-Authored-By` or `Claude-Session` lines.

## Review Focus

1. **Vault path spelled differently from `obsidian.json`** (relative `--vault`, symlinked vault, trailing slash, `MISE_CONFIG_ROOT` in hook mode) → still recognised as open. Test: Task 2.
2. **`obsidian.json` missing, unreadable, malformed, or without `vaults`** → treated as "not open": no `vault=` call, no warning, usual reminder. Test: Task 2.
3. **Two known vaults with the same name** (Obsidian allows the same folder name at different paths) → `vault=<name>` could reload the wrong one: skip with a warning naming the duplicate. Test: Task 2.
4. **Vault name with spaces** (`My Vault`) → passed as one argv element `vault=My Vault`. Test: Task 2.
5. **`obsidian` binary not on PATH while the socket exists** (e.g. a Flatpak install) → warning + reminder, exit code unchanged. Test: Task 3.

---

## File Structure

```text
cli/internal/obsidian/obsidian.go        Client, Reload, VaultOpen, VaultName, path defaults, sentinel errors
cli/internal/obsidian/obsidian_test.go   unit tests with fake socket / obsidian.json / runner
cli/cmd/obsidian-mise/main.go            --reload-obsidian flag, output
cli/cmd/obsidian-mise/main_test.go       flag tests with a fake Reloader
cli/e2e/obsidian_e2e_test.go             three opt-in Obsidian tests
cli/e2e/obsidian_test.go                 obsidianReloadToml helper (+ sandbox env fix if needed)
README.md                                Linux recommendation
docs/superpowers/specs/2026-11-30-reload-obsidian-design.md   "Verified" section (Task 1)
```

---

### Task 1: Verify Obsidian's behaviour before building

**Files:**

- Modify: `docs/superpowers/specs/2026-11-30-reload-obsidian-design.md` (append a `## Verified (Task 1)` section)

**Interfaces:**

- Produces: the facts Tasks 2–4 rely on, written into the spec.

Requires Obsidian running on Linux with `mise-e2e-vault` known to it. Use the e2e suite's vault only (it carries the `.mise-e2e-vault` marker).

- [ ] **Step 1: `open` flag tracks the window.** With `mise-e2e-vault` open, read its entry in `~/.config/obsidian/obsidian.json`. Close its window (e.g. `obsidian vault=mise-e2e-vault eval "code=setTimeout(() => window.close(), 100); true"`), wait 2 s, read again. Reopen it (`obsidian vault=mise-e2e-vault vault`), wait for load, read again. Expected: `"open": true` → absent or `false` → `true`.
- [ ] **Step 2: record CLI output shapes**, exit codes included, for: `obsidian vaults verbose`; `obsidian vault=mise-e2e-vault command id=app:reload`; `obsidian vault=mise-e2e-vault command id=no-such-command`; `obsidian vault=no-such-vault command id=app:reload` (run this one ONLY if it cannot open anything — skip if unsure). Note whether failures give a non-zero exit or only an error string.
- [ ] **Step 3: decide.** If Step 1 does not hold, STOP and report — the "never open a closed vault" rule depends on it. Otherwise write both results into the spec's new section, including the exact failure signal Task 2 must detect.
- [ ] **Step 4: Commit** `git add docs/superpowers/specs/2026-11-30-reload-obsidian-design.md && git commit -m "docs: record Obsidian CLI behaviour the reload flag relies on"`

---

### Task 2: `internal/obsidian` package

**Files:**

- Create: `cli/internal/obsidian/obsidian.go`
- Test: `cli/internal/obsidian/obsidian_test.go`

**Interfaces:**

- Consumes: Task 1's verified output shapes and failure signal.
- Produces:
  - `var ErrUnsupported, ErrNotRunning, ErrVaultNotOpen error` (sentinels; callers use `errors.Is`)
  - `type Client struct { GOOS, SocketPath, ConfigPath string; Run func(ctx context.Context, args ...string) (string, error) }` — `Run` execs `obsidian` with the args, `cmd.Dir = os.TempDir()`, returns stdout; an error when the binary is missing or Task 1's failure signal appears.
  - `func System() *Client` — `runtime.GOOS`, default paths from the real env/home, real `Run` (10 s timeout).
  - `func DefaultSocketPath(getenv func(string) string, home string) string`
  - `func DefaultConfigPath(getenv func(string) string, home string) string`
  - `func (c *Client) VaultOpen(vaultRoot string) (bool, error)` — missing/unreadable/malformed config → `false, nil`.
  - `func (c *Client) VaultName(ctx context.Context, vaultRoot string) (string, error)` — parses `obsidian vaults verbose`; error if no line matches the path, or if the matched name is shared by another listed vault.
  - `func (c *Client) Reload(ctx context.Context, vaultRoot string) (name string, err error)` — order: GOOS check (`ErrUnsupported`) → dial `SocketPath` as `unix`, 1 s timeout (`ErrNotRunning`) → `VaultOpen` (`ErrVaultNotOpen`) → `VaultName` → `Run(ctx, "vault="+name, "command", "id=app:reload")`.

- [ ] **Step 1: Write failing tests** (fake socket = `net.Listen("unix", <tempdir>/s.sock)`; fake config written to a temp file; `Run` replaced by a recorder returning canned output)

```go
func TestDefaultPaths(t *testing.T)            // XDG_RUNTIME_DIR=/run/u → /run/u/.obsidian-cli.sock; unset → <home>/.obsidian-cli.sock; XDG_CONFIG_HOME=/c → /c/obsidian/obsidian.json; unset → <home>/.config/obsidian/obsidian.json
func TestReloadUnsupportedOS(t *testing.T)      // GOOS "darwin" → errors.Is(err, ErrUnsupported); recorder saw no calls
func TestReloadNotRunning(t *testing.T)         // no socket file → ErrNotRunning, no calls
func TestReloadStaleSocketFile(t *testing.T)    // regular file at SocketPath → ErrNotRunning, no calls
func TestReloadVaultNotOpen(t *testing.T)       // entry with "open" absent/false → ErrVaultNotOpen; recorder saw NO call containing "vault="
func TestVaultOpenBadConfig(t *testing.T)       // missing file, "{", `{"cli":true}` → false, nil
func TestVaultOpenPathSpellings(t *testing.T)   // config path "/x/v/" vs root "/x/v"; root via symlink → true
func TestReloadHappyPath(t *testing.T)          // open + `vaults verbose` "My Vault\t<root>\nother\t/o" → name "My Vault"; last call args == ["vault=My Vault","command","id=app:reload"]
func TestVaultNameNoMatch(t *testing.T)         // root absent from listing → error mentioning the path
func TestVaultNameDuplicate(t *testing.T)       // "v\t<root>\nv\t/elsewhere" → error containing `"v"` and "same name"
func TestReloadRunFailure(t *testing.T)         // Run returns error on the reload call → returned error wraps it
```

- [ ] **Step 2: Run** `cd cli && go test ./internal/obsidian/` — Expected: FAIL (undefined: Client …)
- [ ] **Step 3: Implement** per Interfaces; compare paths with `filepath.EvalSymlinks` falling back to `filepath.Clean(filepath.Abs(p))`.
- [ ] **Step 4: Run** `cd cli && go test ./internal/obsidian/ && go vet ./...` — Expected: PASS
- [ ] **Step 5: Commit** `git add -A && git commit -m "feat(cli): internal/obsidian client for reloading an open vault"`

---

### Task 3: `--reload-obsidian` flag

**Files:**

- Modify: `cli/cmd/obsidian-mise/main.go`
- Test: `cli/cmd/obsidian-mise/main_test.go`

**Interfaces:**

- Consumes: `obsidian.Client.Reload`, sentinels (Task 2).
- Produces: `type reloader interface { Reload(ctx context.Context, vaultRoot string) (string, error) }`; `run(args []string, stdout, stderr io.Writer, m mise.Runner, rl reloader) int` (and `runSync` likewise); `main` passes `obsidian.System()`. The existing `runCLI` test helper passes a reloader that fails the test if called.

Behaviour after `vaultsync.Run` (replacing the current reminder block at `main.go:109-111`): if `--reload-obsidian` and `res.Changed && !opts.DryRun && err == nil`, call `rl.Reload(ctx, vaultRoot)` where `vaultRoot` is `opts.Vault` made absolute; then print per the Global Constraints. Without the flag, behaviour is unchanged.

- [ ] **Step 1: Write failing tests** (fake reloader records calls and returns a canned result)

```go
func TestReloadFlagSuccess(t *testing.T)        // changed sync → stdout ends "Reloaded Obsidian (vault v).", no reminder line, exit 0, reloader called once with the absolute vault root
func TestReloadFlagNotChanged(t *testing.T)     // second sync (no changes) → reloader not called, no reminder
func TestReloadFlagDryRun(t *testing.T)         // --dry-run → reloader not called
func TestReloadFlagFatalError(t *testing.T)     // missing mise.lock → reloader not called, exit 1
func TestReloadFlagPartialFailureReloads(t *testing.T) // Failed with changes → reloader called, exit 1
func TestReloadFlagUnsupported(t *testing.T)    // ErrUnsupported → stderr exact Linux-only line, stdout reminder, exit 0
func TestReloadFlagQuietSkips(t *testing.T)     // ErrNotRunning and ErrVaultNotOpen → no stderr, reminder on stdout, exit 0
func TestReloadFlagOtherError(t *testing.T)     // errors.New("exec: \"obsidian\": executable file not found in $PATH") → stderr "! could not reload Obsidian: exec: … ; reload it yourself" (exact format from Global Constraints), reminder, exit 0
func TestNoReloadFlagUnchanged(t *testing.T)    // without the flag → reloader never called, reminder as before
```

- [ ] **Step 2: Run** `cd cli && go test ./cmd/...` — Expected: FAIL
- [ ] **Step 3: Implement**
- [ ] **Step 4: Run** `cd cli && go test ./... && go vet ./... && go vet -tags e2e ./...` — Expected: PASS
- [ ] **Step 5: Commit** `git add -A && git commit -m "feat(cli): --reload-obsidian reloads the open vault after a sync"`

---

### Task 4: Obsidian suite tests

**Files:**

- Modify: `cli/e2e/obsidian_test.go` (helper), `cli/e2e/obsidian_e2e_test.go` (tests)

**Interfaces:**

- Consumes: existing helpers `newObsidianSandbox`, `obsidianToml`, `mustMise`, `reloadVault`, `keepAwake`, `waitLoaded`, `readEnabled`, `closeVault`, `openVault`, `evalJSON`, `waitFor`, `expectNoErrors`, consts `alphaID`, `betaID`.
- Produces: `func obsidianReloadToml(pins ...string) string` — `obsidianToml` with the hook `postinstall = "obsidian-mise sync --reload-obsidian"`.

Reference: the throwaway that proved the approach (hook ran `obsidian … command id=app:reload` directly) used `window.__miseE2EStale = true` before the install, then waited for `window.__miseE2EStale !== true && app.workspace.layoutReady`, re-applied `keepAwake`, and asserted the condition held for 10 s polling every 150 ms. If the sandbox env overrides `HOME` or `XDG_CONFIG_HOME`/`XDG_RUNTIME_DIR`, pass the real values through for these tests so the hook's `obsidian-mise` finds Obsidian's socket and `obsidian.json`.

- [ ] **Step 1: Write the tests**

```go
func TestObsidianReloadFlagKeepsRemoval(t *testing.T)
// alpha+beta installed & loaded; switch to obsidianReloadToml(alpha) ; mise install →
// reload completes; for 10s readEnabled never contains beta; waitLoaded {alpha:1.0.0}; install output contains "Reloaded Obsidian"
func TestObsidianReloadFlagKeepsNewPluginBesideUpgrade(t *testing.T)
// alpha 1.0.0 → obsidianReloadToml(alpha 1.1.0, beta 1.0.0) → for 10s beta stays enabled; waitLoaded {alpha:1.1.0, beta:1.0.0}; expectNoErrors
func TestObsidianReloadFlagLeavesClosedVaultClosed(t *testing.T)
// alpha installed; closeVault; obsidianReloadToml(alpha 1.1.0); mise install → output lacks "Reloaded Obsidian";
// after 3s obsidian.json still has the vault not open (Task 1 verified the flag flips on open); then openVault to restore
```

- [ ] **Step 2: Run** `cd cli && go test -tags 'e2e obsidian' -run 'TestObsidianReloadFlag' -v ./e2e/` — Expected: PASS (they exercise Task 3's code; a failure here is a real bug — fix it in the owning package with a unit test)
- [ ] **Step 3: Run the whole Obsidian suite once** `cd cli && go test -tags 'e2e obsidian' ./e2e/` — Expected: PASS (the two rewrite-pinning tests still pass: without the flag the rewrite still happens)
- [ ] **Step 4: Commit** `git add -A && git commit -m "test(e2e): Obsidian suite proves --reload-obsidian survives open-vault syncs"`

---

### Task 5: README

**Files:**

- Modify: `README.md`

- [ ] **Step 1: Update** the hook example's notes and the "Close the vault…" / "Reload Obsidian…" bullets: on Linux, recommend `postinstall = "obsidian-mise sync --reload-obsidian"`; with it, syncing with the vault open is safe and Obsidian reloads itself; it needs Obsidian's command line interface turned on in Obsidian's settings (check the setting's exact name and location in Obsidian before writing it); it never starts Obsidian or opens a closed vault; it is a race the reload wins in about a second against Obsidian's delayed rewrite (verified by the Obsidian suite). Keep the close-the-vault advice for runs without the flag and for macOS/Windows.
- [ ] **Step 2: Verify** every command, flag and message in the README text against `main.go` and `internal/obsidian` (grep each string).
- [ ] **Step 3: Commit** `git add README.md && git commit -m "docs: recommend --reload-obsidian on Linux"`
