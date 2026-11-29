# mise-managed Obsidian plugins — Design

Status: ready for author approval · 2026-11-28

## Intent

mise already pins per-project dependencies (Go SDK, JDK, …) and editors like VS Code pick
them up from the project folder. This project applies the same model to Obsidian: **the vault
is the project**, a `mise.toml` at the vault root lists the Obsidian plugins it uses, and mise
tracks, installs, pins, and updates them. It covers both official community plugins and
GitHub-only plugins that would normally need the BRAT plugin.

Why: the author uses mise for more and more of their package management and wants to see how
far it stretches as a general dependency manager. The first audience is the author's own
vaults; the goal is to **publish it for other mise users eventually**, so it must work on
Linux, macOS, and Windows and be installable in a few lines of `mise.toml`.

Primary interface is the **terminal** (`mise install`, `mise up`, `mise outdated`). An
in-Obsidian UI is a possible later phase, not part of this design.

## Goals

1. Declare plugins in `<vault>/mise.toml` and get them installed into
   `<vault>/.obsidian/plugins/<id>/` with `mise install`.
2. Community plugins by ID (`obsidian:dataview`) and GitHub-only plugins by repo
   (`obsidian:github:owner/repo`) — the BRAT use case.
3. Pin exact versions or follow `latest`; opt-in pre-releases per plugin (BRAT betas).
4. Standard mise workflows work unchanged: `mise ls-remote`, `mise outdated`, `mise up`,
   `mise use`.
5. Several vaults on one machine can each pin different versions of the same plugin.
6. Works on Linux, macOS, Windows with no runtime beyond mise and the shipped binary.
7. A vault shared between desktop machines **via git** resolves identical plugin versions on
   every machine (via a committed `mise.lock`).

## Non-goals

- In-Obsidian UI / an Obsidian plugin (possible later phase).
- Obsidian mobile. Mobile gets the files via whatever already syncs the vault
  (Obsidian Sync, git, iCloud, Syncthing); this tool doesn't run there.
- Managing themes, CSS snippets, or Obsidian itself.
- Checking a plugin's `minAppVersion` against the installed Obsidian version.
- Being the source of truth for the whole vault: plugins not in `mise.toml` are not ours.

## Anti-goals (failure even if it "works")

- **Touching hand-installed plugins.** Anything the user installed through Obsidian or by
  hand, and that is not in `mise.toml`, is never modified, disabled, or removed.
- **Touching plugin settings.** `data.json` (and any file other than the release files we
  copy) is never written or deleted.
- **Re-enabling a plugin the user disabled** in Obsidian.
- **Downloading during sync.** The CLI itself never downloads; it copies from mise's local
  store. (It calls `mise ls`, which may contact GitHub to resolve versions of tools that
  aren't installed — acceptable; sync does not force mise offline. *Builder-check call.*)

## Constraints learned from the spike

A throwaway spike (`spike/`, notes in `spike/NOTES.md`) proved the model with `dataview` in two
vaults on mise 2026.11.10. Findings that shape this design:

- **mise installs each tool version once per machine**, into its own store
  (`$MISE_DATA_DIR/installs/obsidian-<id>/<version>/`). Obsidian only loads plugins from inside
  the vault. So a separate step must copy files from the store into each vault.
- **That copy cannot live in the backend's Lua hooks.** In `BackendInstall` it runs only for
  the first vault that needs a version ("already installed" for the rest). In
  `BackendExecEnv` it runs on every env resolution, for versions the current vault didn't
  request, and its result is cached. Hooks have no reliable notion of "the vault asking".
- **`[hooks] postinstall` in the vault's `mise.toml` runs on every `mise install`, even when
  everything is already installed.** This is the trigger for the copy.
- **`mise ls --current --json`** (run in the vault) gives, per tool, the resolved `version`,
  `install_path`, `installed`, and `source.path`. This is the sync step's input.
- **A plugin's `manifest.json` version can be wrong** (dataview's 0.5.70 release ships
  `"version": "0.5.68"`). Never use it to decide what's installed.
- Backend plugins needed **no experimental setting** on mise 2026.11.10.
- `mise install` in a vault also installs the user's global tools. Not our problem, but docs
  should say so.
- Unauthenticated GitHub API is 60 requests/hour; mise users commonly have `GITHUB_TOKEN`.
- mise's `minimum_release_age` setting warns when versions have no release date.

Verified in a follow-up round (same sandbox, after the review):

- **Tool options reach `BackendListVersions`** (`ctx.options.prerelease == true`), and
  resolution is per-config: vault C with `prerelease = true` resolved `latest` to
  `2.3.0-beta.1` of `TfTHacker/obsidian42-brat`; vault D without it resolved `2.2.0`, on the
  same machine. mise does not filter beta-looking versions itself — the backend decides.
- **When `postinstall` fires**: always on `mise install` (even if nothing was installed);
  on `mise use`; on `mise up` / `mise up --bump` **only when something was installed**. So
  if vault A already downloaded a new version, vault B's `mise up` installs nothing and does
  not sync — vault B needs `mise install` or `obsidian-mise sync`. Docs must say this.
- **`mise up` may uninstall old versions** another vault still pins (it "checks tracked
  configs" but this wasn't proven safe). Sync must handle "not installed" gracefully.
- **When mise can't resolve a tool** (offline, rate-limited, network down),
  `mise ls --current --json` **omits it entirely** (prints a WARN, returns `{}` for it) —
  it does not appear as `installed: false`. A sync that treats "absent from mise's output"
  as "removed from mise.toml" would delete plugins. See sync step 6.

## Approaches considered

| | Approach | Trade-off | Outcome |
|---|---|---|---|
| A | **Lua backend plugin + small Go CLI** (`obsidian-mise sync`) installed by mise from GitHub releases; vault `postinstall` hook calls it | No runtime needed, identical on all OSes, author works in Go; two artifacts to publish | **Chosen** |
| B | Lua backend + TypeScript sync script shipped in the plugin, run with mise-installed Bun | Could share code with a future Obsidian UI; ~50 MB runtime per user to copy three files, more first-run failure points | Rejected |
| — | Sync inside Lua hooks | Spike showed it's unreliable (see constraints) | Ruled out |
| — | One Go tool, no mise backend | Drops the point: mise tracking the versions | Ruled out |

A future Obsidian UI, if built, shells out to `obsidian-mise` rather than sharing code.

## Design

### Components

1. **`mise-obsidian`** — a mise Lua backend plugin (own Git repo). Users install it as
   backend name `obsidian`. Responsible for: resolving a plugin to a GitHub repo, listing
   versions, downloading release files into mise's store. Nothing else.
2. **`obsidian-mise`** — a Go CLI (own Git repo, or a `cli/` dir in the same repo — builder's
   call). Responsible for: copying the resolved versions from mise's store into the vault,
   enabling them, removing ones dropped from `mise.toml`, and keeping a record of what it manages.

Names are provisional (author's call before publishing).

### What a user writes

```toml
# <vault>/mise.toml
[tools]
"github:hoshposh/mise-obsidian"      = "latest"          # the sync CLI
"obsidian:dataview"                 = "latest"
"obsidian:templater-obsidian"       = "2.9.1"
"obsidian:github:someone/beta-thing" = { version = "latest", prerelease = true }

[hooks]
postinstall = "obsidian-mise sync"
```

Plus, once per machine: `mise plugins install obsidian https://github.com/hoshposh/mise-obsidian`.

Day to day: `mise install` (install + sync, always), `mise outdated`, `mise up` (syncs only if
it installed something — follow with `mise install` if another vault already fetched the new
version), `mise use obsidian:<id>@<v>` (syncs), `obsidian-mise sync` by hand any time.

### Backend plugin (Lua)

Hooks: `BackendListVersions`, `BackendInstall`, `BackendExecEnv` (required);
`BackendListTools`/`BackendSearchTools` optional (nice for `mise search`, builder's call).

- **Tool name resolution** (`ctx.tool`):
  - `github:owner/repo` or anything containing `/` → that GitHub repo.
  - otherwise a community plugin ID → look up `repo` in
    `https://raw.githubusercontent.com/obsidianmd/obsidian-releases/master/community-plugins.json`.
    Cache this file in `RUNTIME.cacheDirPath` (TTL ~1 day; builder's call). If the ID isn't
    found, also check `community-plugins-removed.json` and say "removed from the community
    directory" rather than "not found".
- **Versions**: GitHub releases API, paginated. Strip a leading `v` (wrap `gsub` in parens).
  Return oldest-first with `created_at` (fixes `minimum_release_age` warnings). Skip drafts.
  Skip pre-releases unless `ctx.options.prerelease == true`.
- **Install**: find the release whose tag matches `ctx.version` (with or without `v`),
  download `main.js` and `manifest.json` (required — error if missing) and `styles.css`
  (optional) into `ctx.install_path`. If the GitHub API returns an asset `digest`
  (`sha256:…`), verify with the `checksum` module; otherwise proceed. Return `{}`.
  No vault access, no side effects outside `install_path`.
- **ExecEnv**: return `{ env_vars = {} }`. Nothing goes on PATH.
- **Auth**: send `Authorization: Bearer $GITHUB_TOKEN` (or `GH_TOKEN`) when set. On HTTP
  403/429 from GitHub, error with a message telling the user to set `GITHUB_TOKEN`.
- Use only mise's built-in Lua modules (`http`, `json`, `file`, `checksum`) — no `cmd.exec`
  shelling to `cp` (not portable).

### Sync CLI (Go)

`obsidian-mise sync [--vault <path>] [--dry-run] [--backend obsidian]`

1. **Find the vault**: `--vault` or the current directory. Must contain `.obsidian/`; otherwise
   exit non-zero with a clear message (protects against running from a non-vault dir).
2. **Ask mise**: run `mise ls --current --json` with the vault as cwd. Keep entries whose key
   starts with `<backend>:` (default `obsidian:`).
   - Only entries whose `source.path` is inside the vault count (a stray `obsidian:*` in the
     user's global config must not be pushed into every vault). Builder: confirm how
     `source.path` behaves for tools from parent-dir configs and decide whether those count;
     default to "vault's own `mise.toml` / `mise.*.toml` / `.mise.toml` only".
   - Entries with `installed: false` → warn "run `mise install`" and skip.
3. **Read the plugin ID** from `<install_path>/manifest.json` → `id` (ID is reliable;
   version is not).
4. **Copy** `main.js`, `manifest.json`, `styles.css` (if present) into
   `.obsidian/plugins/<id>/`. Write atomically (temp file + rename). Never touch other files in
   that folder.
5. **Enable**: add `<id>` to `.obsidian/community-plugins.json` **only when the sync first
   installs it**. If a managed plugin is later absent from that list, the user disabled it —
   leave it disabled.
6. **Remove dropped plugins**: a managed plugin is "dropped" only when its tool key is **no
   longer declared** in the vault's mise config files — determined by the CLI reading those
   TOML files itself, never by absence from `mise ls` output (which also happens when mise
   can't resolve a version). If mise reported any resolution failure for an `obsidian:` tool,
   skip all removals this run and say so. For each dropped ID, delete only the three release
   files we wrote (keep `data.json` and the folder if anything else remains), and remove the
   ID from `community-plugins.json`.
7. **Write the managed record** `.obsidian/mise-managed.json`:

   ```json
   { "version": 1,
     "plugins": { "dataview": { "tool": "obsidian:dataview", "version": "0.5.70",
                                 "files": { "main.js": "sha256:…", "manifest.json": "sha256:…" } } } }
   ```

8. Print one line per change (`+ dataview 0.5.70`, `~ templater 2.9.0 → 2.9.1`, `- old-plugin`)
   and nothing for unchanged plugins.

**Conflicts and edge cases** (all decided):

- **Hand-installed plugin with the same ID as one added to `mise.toml`** → mise adopts it:
  overwrite the three release files, keep `data.json`, record it as managed, print a note.
  It was already enabled or not; leave that state as-is.
- **Managed plugin's files changed since the last sync** (e.g. Obsidian's built-in updater
  ran) → `mise.toml` wins: overwrite, print a warning that the file was changed outside mise.
  Detected by comparing current hashes with the record.
- **Plugin removed from `mise.toml` but its files changed since our last write** → still
  remove only our three files (they're ours by record); print a note.
- **Obsidian is open** while syncing: Obsidian may hold its own copy of
  `community-plugins.json` in memory and write it back. Sync prints a reminder to reload
  Obsidian when it changed anything. Verified (and pinned by the Obsidian e2e suite,
  `cli/e2e/obsidian_e2e_test.go`): when a loaded plugin's files change or disappear,
  Obsidian rewrites the file from memory shortly after, undoing removals and disabling a
  plugin added alongside an upgrade. Adding plugins alone, and changing other settings, is
  safe. The README says to close the vault before a sync that upgrades or removes plugins.
- **Missing `community-plugins.json`** → create it.
- **`mise` not on PATH / `mise ls` fails** → exit non-zero with mise's stderr.

### Multiple machines (git) — `mise.lock` required

The author's vaults are shared between desktop machines through git. Without a lock, `latest`
resolves per machine and two machines would keep overwriting each other's plugin files.

- **Decided (author):** `mise.lock` is required. Verified in the sandbox: with an empty
  `mise.lock` present and lockfiles enabled, `mise install` writes
  `[[tools."obsidian:github:TfTHacker/obsidian42-brat"]] version = "2.2.0" specifiers = ["latest"]`
  and later resolution uses the locked version.
- **Sync enforces it:** if the vault has no `mise.lock`, `obsidian-mise sync` exits non-zero
  with: how to create one (`touch mise.lock && mise install`, plus enabling mise's lockfile
  setting if it's off), and why. Escape hatch `--allow-no-lock` for single-machine users.
  *(Escape hatch is a builder-check call.)*
- **Sync also checks the lock covers every declared `obsidian:` tool**; if one is missing
  from the lock, error and tell the user to run `mise install` (which updates the lock).
  *(Builder-check call — catches "added a plugin, forgot to commit the lock".)*
- **What to commit** (README; *builder-check call*): `mise.toml`, `mise.lock`,
  `.obsidian/mise-managed.json`, **and** the synced plugin files in `.obsidian/plugins/<id>/`.
  Committing the plugin files means a fresh clone, or Obsidian Git on mobile, has working
  plugins before mise runs; with the lock, every machine's sync writes identical bytes so
  the hashes in `mise-managed.json` match and sync is a no-op after `git pull` unless
  versions changed. `data.json` commit policy stays the user's choice.
- **Update flow:** on one machine `mise up` (or `mise up --bump`) → lock + plugin files +
  record change → commit → other machines `git pull` then `mise install` (downloads into the
  local mise store and syncs; files already match, so nothing changes in the vault).
- **"Changed outside mise" warning** must compare against the record *as committed*: after a
  pull, files and record arrive together and match, so no false warnings.

Exit codes: 0 success (including "nothing to do"), non-zero on any error. Partial failures
(one plugin fails to copy) continue with the others, then exit non-zero.

### Distribution

- **CLI**: GoReleaser builds for linux/darwin/windows × amd64/arm64 to GitHub releases, with
  archive names mise's `github:` backend auto-detects. Pure Go, no cgo.
- **Backend plugin**: GitHub repo installable with `mise plugins install obsidian <url>`.
  Getting into mise's registry is a later step.
- README with the `mise.toml` snippet above, `mise.lock` setup and what to commit, the
  `GITHUB_TOKEN` note, the "global tools also install" note, the "`mise up` syncs only when it
  installs something" note, and the Obsidian-reload note.

### Testing

- **Go**: unit tests against temp-dir vaults with a stubbed `mise ls` (inject the command or
  its JSON). Cover: fresh install, version change, removal, adoption of hand-installed,
  user-disabled stays disabled, `data.json` untouched, hand-installed untouched, outside-mise
  file changes, non-vault dir refusal, dry run, **no `mise.lock` → error / `--allow-no-lock`**,
  **lock missing a declared tool → error**, **mise resolution failure → no removals**.
- **Two-machine simulation** (end to end): two separate sandboxed mise data dirs sharing one
  git-cloned vault; machine A `mise up` + commit, machine B pull + `mise install`; assert
  identical hashes and no "changed outside mise" warnings.
- **End to end**: a script like the spike's — sandboxed `MISE_DATA_DIR`/`CACHE`/`STATE`,
  empty `MISE_GLOBAL_CONFIG_FILE`, `MISE_CEILING_PATHS`, link the local backend, two vaults with
  different pins, assert by file **hash**, not manifest version. Run in CI on Linux, macOS,
  Windows (GitHub Actions; needs `GITHUB_TOKEN` for API limits).
- **Lua**: exercised through the end-to-end script; unit tests optional.

## Left to the builder

- Monorepo vs. two repos; final names.
- Registry cache TTL and location details.
- `BackendListTools` / `BackendSearchTools` (search across the community directory).
- Whether `obsidian-mise` gets a `status` command in v1 (list managed plugins, drift).
- Exact CLI output formatting; logging verbosity flags.
- Exact mise setting name/version requirement for lockfiles (verified working on 2026.11.10
  with `MISE_LOCKFILE=1`); state the minimum mise version in the README.
