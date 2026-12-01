# `obsidian-mise sync --reload-obsidian` — Design

Status: draft for author approval · 2026-11-30

## Intent

When a vault is open in Obsidian and a sync upgrades or removes a plugin, Obsidian rewrites
`.obsidian/community-plugins.json` from its in-memory list shortly afterwards, undoing the sync
(a removed plugin stays enabled; a plugin added beside an upgrade ends up disabled). The README
therefore says to close the vault before such syncs. A throwaway test inside the Obsidian e2e
suite showed that an automatic **Reload app without saving**, fired from the postinstall hook right
after the sync, beats that rewrite: 6/6 trials kept the synced list, while the suite's two
rewrite-pinning tests (same scenarios, no reload) reproduced the rewrite in the same session.

Goal: an opt-in flag so a vault's hook can be `postinstall = "obsidian-mise sync --reload-obsidian"`
and syncing with the vault open becomes safe — on Linux.

## Goals

1. After a sync that changed plugins, reload the vault's open Obsidian window without saving.
2. Make the close-the-vault advice unnecessary on Linux for people who use the flag.

## Non-goals

- macOS and Windows (author decision: Linux only for now). There the flag prints one line and
  does nothing else.
- Reloading when the sync changed nothing, or on `--dry-run`.
- Talking to Obsidian's socket directly (approach B, rejected).

## Anti-goals (failure even if it "works")

- **Launching Obsidian.** Without its CLI socket the `obsidian` binary starts the app.
- **Opening a closed vault.** Any `obsidian vault=<name> …` call opens that vault if it is closed.
- **Changing the sync's outcome or exit code** because a reload step failed.

## Approaches

| | Approach | Trade-off | Outcome |
|---|---|---|---|
| A | Shell out to the `obsidian` CLI: socket check → `obsidian.json` open check → name lookup via `obsidian vaults verbose` → `obsidian vault=<name> command id=app:reload` | Exactly the tested path; needs Obsidian's CLI (which provides the socket anyway) | **Chosen** |
| B | Speak Obsidian's socket protocol from Go | Undocumented protocol, can break on any Obsidian update; ~100 ms saved is irrelevant to the race | Rejected |
| C | Documented hook recipe, no flag | Opens closed vaults, reloads when nothing changed, hard-codes the vault name | Rejected |

## Design

`obsidian-mise sync [--reload-obsidian] …`. With the flag, after `vaultsync.Run` returns:

1. **When to try:** only if `Changed` is true, not `--dry-run`, and there was no fatal error.
   (`Failed` with some changes still reloads — the changed plugins should load.)
2. **Platform:** if `runtime.GOOS != "linux"`, print to stderr
   `! --reload-obsidian is only supported on Linux; reload Obsidian yourself` and keep the usual
   reload reminder. Stop.
3. **Obsidian running:** socket at `$XDG_RUNTIME_DIR/.obsidian-cli.sock`, else
   `~/.obsidian-cli.sock` (same rule as the e2e suite). Dial it as a Unix socket with a short
   timeout (a stale file after a crash must not count). Not reachable → no reload, no message
   beyond the usual reminder. *(Builder-check call: silent, since "Obsidian isn't running" is a
   normal state.)*
4. **Vault open:** read `$XDG_CONFIG_HOME/obsidian/obsidian.json` (default
   `~/.config/obsidian/obsidian.json`); find the entry whose `path` is the vault root (compare
   symlink-resolved paths) and require `"open": true`. Not open → no reload, usual reminder.
   **This must be verified first** (see Open item).
5. **Vault name:** run `obsidian vaults verbose`; lines are `<name>\t<path>`; pick the line whose
   path matches the vault root. No match → warning, usual reminder.
6. **Reload:** run `obsidian vault=<name> command id=app:reload` (working directory: the OS temp
   dir, as the e2e suite does), with a timeout of about 10 s.
7. **Output:** on success, print `Reloaded Obsidian (vault <name>).` in place of
   `Reload Obsidian to pick up plugin changes.`. On any failure in steps 5–6, print
   `! could not reload Obsidian: <reason>; reload it yourself` to stderr and keep the reminder.
   Exit code is never affected by the reload step.

Structure: a small `cli/internal/obsidian` package with an injectable seam (paths for the socket
and `obsidian.json`, and a command runner) so unit tests can fake the app; `cmd/obsidian-mise`
wires the flag. `vaultsync` is unchanged.

## README

Linux: recommend `postinstall = "obsidian-mise sync --reload-obsidian"`; with it, syncing with the
vault open is safe, so the close-the-vault advice applies only without the flag (and on
macOS/Windows). Say plainly that it is a race the reload wins in about a second against Obsidian's
roughly half-second-plus timer, verified by the Obsidian suite.

## Testing

- **Unit** (`internal/obsidian`, `cmd/obsidian-mise`): fake socket (a listening Unix socket in a
  temp dir), fake `obsidian.json`, fake `obsidian` runner. Cases: not Linux → message, no calls;
  socket missing or stale → no calls; vault not open → no `vault=` call ever; name not found →
  warning; reload succeeds → "Reloaded" line, no reminder; reload fails → warning + reminder,
  exit code unchanged; no changes / dry run / fatal error → no calls.
- **Obsidian suite** (build tags `e2e obsidian`, opt-in, Linux): promote the two throwaway tests
  using `--reload-obsidian` in the hook (removal stays removed; plugin added beside an upgrade
  stays enabled; each held for 10 s); add **closed vault is not opened**: close the vault, sync
  with the flag, assert the window did not reopen and no reload happened.

## Open item (first plan step)

Verify that Obsidian sets `"open": false` (or drops `open`) in `obsidian.json` when a vault window
closes, and sets it again on open. If it is not reliable, stop and bring it back to the author —
the anti-goal "never open a closed vault" depends on it.

## Left to the builder

Exact package/file names inside `internal/obsidian`; timeouts within the ranges above; how the fake
socket is created in tests.

## Verified (Task 1)

Obsidian 1.15.1 (installer 1.12.4), Linux, 2026-11-30, against `mise-e2e-vault`:

- **`open` tracks the window.** `obsidian.json` entry: `"open": true` while open → the key is
  **absent** after the window closes → `"open": true` again after any CLI call reopens it. So
  "open" means `"open": true`; absent or `false` means closed.
- **Every CLI call targeting a closed vault reopens it**, even one that then fails (a call made while
  the window was still loading printed `Error: Command "vault" not found…` but the vault opened).
- **Exit status is always 0**, success or failure. Failures print a line starting `Error: `:
  - `command id=no-such-command` → `Error: Command "no-such-command" not found. Use "commands" to list available command IDs.`
  - unknown subcommand → `Error: Command "no-such-subcommand" not found. It may require a plugin to be enabled.`
- **Success of the reload** prints exactly `Executed: app:reload`. Detection rule for Task 2: the
  reload succeeded only if stdout contains the line `Executed: app:reload`; otherwise it failed, and
  the reason is the output (trimmed).
- **`obsidian vaults verbose`** prints one `<name>\t<path>` line per known vault, exit 0.
- Not probed: `vault=<unknown name>` (could open a vault picker; not needed, since names are only
  ever taken from `vaults verbose`).
