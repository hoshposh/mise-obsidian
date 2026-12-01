# mise-obsidian

Manage the plugins in an Obsidian vault with [mise](https://mise.jdx.dev). The vault is the
project: a `mise.toml` at the vault root lists the plugins it uses, and mise installs, pins and
updates them like any other tool.

It covers official community plugins (`obsidian:dataview`) and GitHub-only plugins that would
otherwise need BRAT (`obsidian:github:owner/repo`).

![mise install syncs three plugins into a vault, then mise use upgrades one](docs/demo.gif)

Obsidian then loads them on its next reload:

![Obsidian's Community plugins settings listing Calendar, Dataview and Templater, all enabled](docs/obsidian.png)

It has two parts:

- **`mise-obsidian`**, a mise backend plugin (Lua, at the root of this repo). It resolves a
  plugin to its GitHub repo, lists versions, and downloads the release files into mise's store.
- **`obsidian-mise`**, a small Go CLI (in `cli/`). mise installs each tool version once per
  machine, but Obsidian only loads plugins from inside the vault, so the CLI copies the
  versions your vault resolved from mise's store into `.obsidian/plugins/<id>/`. mise runs it
  for you through a `postinstall` hook.

Requires **mise 2026.11.10 or newer**. Works on Linux, macOS and Windows.

## One-time setup

Once per machine:

```sh
mise plugins install obsidian https://github.com/hoshposh/mise-obsidian
mise settings set lockfile true
```

(`mise settings set lockfile true` can be replaced by setting `MISE_LOCKFILE=1`.)

## Set up a vault

Create `mise.toml` in the vault root, next to the `.obsidian/` folder:

```toml
[tools]
"github:hoshposh/mise-obsidian" = "latest"   # installs the obsidian-mise CLI
"obsidian:dataview" = "latest"
"obsidian:templater-obsidian" = "2.9.1"
"obsidian:github:someone/beta-thing" = { version = "latest", prerelease = true }

[hooks]
postinstall = "obsidian-mise sync"
```

The hook needs no arguments: `obsidian-mise` reads the vault path from mise, so vault paths
with spaces work.

**On Linux, add `--reload-obsidian`** so you can sync with the vault open in Obsidian:

```toml
[hooks]
postinstall = "obsidian-mise sync --reload-obsidian"
```

After a sync that changed plugins, `obsidian-mise` tells Obsidian to **Reload app without
saving** that vault and prints `Reloaded Obsidian (vault <name>).`. It uses Obsidian's own
command line, so Obsidian's command line interface must be turned on in Obsidian's settings. It
never starts Obsidian and never opens a vault that is closed: when Obsidian isn't running or the
vault isn't open, it does nothing and prints the usual reload reminder. A failed reload prints a
warning and never fails the sync. This is a race: the reload lands about a second after the
sync, before Obsidian's own delayed rewrite of its plugin list (see Notes), and the Obsidian test
suite checks that it wins. On macOS and Windows the flag only prints a one-line notice.

Then create an empty lockfile and install:

```sh
touch mise.lock
mise install
```

`mise.lock` is required. It makes `latest` resolve to the same version on every machine that
shares the vault. `obsidian-mise sync` refuses to run without it (single-machine users can pass
`--allow-no-lock` to the hook), and it also fails if a declared `obsidian:` plugin is missing
from the lock. That second check runs only when you run `obsidian-mise sync` by hand: the hook
skips it, because mise writes `mise.lock` after the hook runs.

The tool name after `obsidian:` is either a community plugin ID, or `github:owner/repo` for a
plugin that is not in the community directory.

`obsidian-mise` reads plugin declarations only from config files in the vault root:
`mise.toml`, `.mise.toml`, `mise.local.toml` and `mise.<env>.toml`. mise also reads locations
such as `.config/mise.toml` and `.mise/config.toml`, but `obsidian-mise` does not: a plugin
declared there is not synced, and sync warns and skips every removal while it is. Known
limitation: a plugin in `mise.<env>.toml` for an env that is not active makes sync warn that
mise "could not resolve" it, which also skips removals.

### Pre-releases (BRAT-style betas)

Pre-releases are ignored unless you opt in per plugin:

```toml
"obsidian:github:TfTHacker/obsidian42-brat" = { version = "latest", prerelease = true }
```

## Daily use

| Command | What happens |
| --- | --- |
| `mise install` | Installs anything missing, then always syncs the vault. |
| `mise outdated` | Shows plugins with newer versions. |
| `mise up` | Upgrades plugins and syncs, but only if it installed something. |
| `mise use obsidian:dataview@0.5.68` | Changes the version of an already-declared plugin and syncs. |
| `obsidian-mise sync` | Runs the sync by hand. Add `--dry-run` to see what it would do. |

Things worth knowing:

- **A brand-new plugin added with `mise use` is synced by the next `mise install`**, not by
  `mise use` itself. mise runs the `postinstall` hook before it writes `mise.toml` and
  `mise.lock`, so the vault does not declare the plugin yet when the hook runs. Version changes
  of plugins that are already declared, through `mise use` or `mise up`, sync immediately.
- **`mise up` syncs only when it installed something.** If another vault on the same machine
  already fetched the new version, `mise up` installs nothing and does not sync. Follow it with
  `mise install`.
- **Watch for the hook failing.** mise exits 0 even when the `postinstall` hook fails. It
  prints a warning containing "Postinstall hook" instead. If you see one, run
  `obsidian-mise sync` by hand to see the error.
- `mise install` also installs the tools in your global mise config, not just the vault's.
- **One-off versions sync into the vault too.** Running `mise install obsidian:<x>@<other
  version>` or `mise use -g obsidian:<x>@<version>` inside the vault copies that version into
  the vault, and it stays there until the next plain `mise install` puts back the version the
  vault declares.

### What sync does and does not touch

- Copies `main.js`, `manifest.json` and `styles.css` (if the release has one) into
  `.obsidian/plugins/<id>/`.
- Enables a plugin (adds it to `community-plugins.json`) only the first time it installs it. If
  you disable it in Obsidian later, sync leaves it disabled.
- Removes plugins you delete from `mise.toml`: only the release files it wrote, and the plugin's
  entry in `community-plugins.json`.
- Never touches `data.json`, or any plugin that is not in `mise.toml`. If you already installed
  a plugin by hand and then add it to `mise.toml`, mise adopts it: the release files are
  overwritten, `data.json` is kept.
- If a managed plugin's files were changed outside mise (for example by Obsidian's own updater),
  `mise.toml` wins and sync warns that it overwrote them.
- Records what it manages in `.obsidian/mise-managed.json`.
- Never writes or deletes through a symlinked (or junctioned) plugin folder, such as a link to
  a plugin's development repo. Sync leaves that plugin alone with a warning; remove the link to
  let mise manage it.

## Sharing a vault between machines with git

Commit these:

- `mise.toml`
- `mise.lock`
- `.obsidian/mise-managed.json`
- `.obsidian/community-plugins.json`. Without it, other machines get the plugin files but the
  plugins stay disabled.
- `.obsidian/plugins/<id>/` release files for each managed plugin (`main.js`, `manifest.json`,
  `styles.css`)

Committing the plugin files means a fresh clone, or Obsidian Git on mobile, has working plugins
before mise runs. Whether to commit each plugin's `data.json` (its settings) is your choice.

Add a `.gitattributes` so git leaves the plugin files byte for byte alone and keeps the two
generated files on LF line endings (matters with `core.autocrlf` on Windows):

```gitattributes
.obsidian/plugins/** -text
mise.lock text eol=lf
.obsidian/mise-managed.json text eol=lf
```

Update flow: on one machine run `mise up`, commit the changed lock, record and plugin files,
then on the other machines `git pull` and `mise install`. The files already match what the lock
resolves to, so the sync changes nothing and the working tree stays clean.

`mise.lock` is committed, but plugins declared in `mise.local.toml` are not written to it by
mise. `obsidian-mise` does not require them to be locked, since they are machine-local.

**Do not declare plugins in `mise.local.toml` in a vault shared with git.** The managed record
(`.obsidian/mise-managed.json`) is shared, so every other machine sees a managed plugin its own
config does not declare and removes it, and the original machine installs it again on its next
sync, in a loop. Declare shared plugins in `mise.toml`.

## Notes

- **`GITHUB_TOKEN`**: the backend calls the GitHub API, which allows 60 unauthenticated requests
  per hour. Set `GITHUB_TOKEN` (or `GH_TOKEN`) in your environment, as many mise users already
  do. The backend sends it as a bearer token, and tells you to set it if GitHub answers 403 or
  429.
- **Close the vault in Obsidian before a sync that upgrades or removes plugins**, unless the
  hook uses `--reload-obsidian` (Linux), which reloads the vault before this can happen. When the
  files of a plugin Obsidian has loaded change or disappear, Obsidian writes its own list of
  enabled plugins back to `community-plugins.json` a moment later, undoing the sync's edit: a
  removed plugin stays listed as enabled, and a plugin added in the same sync as an upgrade
  ends up disabled. A sync that only adds plugins is safe with the vault open.
- **Reload Obsidian after a sync that changed plugins** (`--reload-obsidian` does this for you
  on Linux): run **Reload app without saving** from the command palette, or reopen the vault.
  `obsidian-mise` prints a reminder. Until then Obsidian runs the old plugins. Reloading by hand
  does not get around the close-the-vault advice above: by the time you switch to Obsidian to
  reload, it has already rewritten the plugin list. Changing settings in the meantime does not
  overwrite `community-plugins.json`, but turning a community plugin on or off does, so reload
  first.
- **Checksums are not verified yet.** mise 2026.11.10 has no Lua checksum module, so the digests
  GitHub reports for release assets are not checked. Verification will turn on automatically
  once mise provides the module.
- **Mobile**: Obsidian mobile gets the plugin files through whatever already syncs your vault
  (Obsidian Git, Obsidian Sync, iCloud, ...). `obsidian-mise` does not run there.
- **Not managed**: themes, CSS snippets, and Obsidian itself. `minAppVersion` is not checked.
- If `mise` cannot resolve a plugin (offline, rate limited), sync skips every removal for that
  run, so a network problem never deletes your plugins. Removals are also skipped while any
  declared plugin is not installed yet.

## Development

```sh
cd cli
go test ./...
go vet ./...
go test -tags e2e ./e2e/    # needs mise on PATH; uses a local fixture server, not GitHub
```

CI runs the same on Linux, macOS and Windows. Pushing a tag `v*` builds the CLI for
linux/darwin/windows on amd64 and arm64 with GoReleaser and publishes a GitHub release.

### Tests in Obsidian

A second end-to-end suite checks what Obsidian itself makes of a sync: that synced plugins load,
that upgrades and removals take effect, and how an open vault reacts to a sync. It drives the
running Obsidian app through the official Obsidian CLI (Obsidian 1.12 or later, with the CLI
turned on), so it runs on your machine only, on Linux or macOS, not in CI.

1. Once: create an **empty** vault named `mise-e2e-vault` in Obsidian (or set
   `OBSIDIAN_E2E_VAULT` to another name). The suite adopts it by writing a `.mise-e2e-vault`
   marker, then deletes its notes, plugins and mise files on every test. It refuses any other
   vault, and an unmarked vault that already has notes.
2. Keep Obsidian running with that vault open, and run:

   ```sh
   cd cli
   go test -count=1 -tags 'e2e obsidian' -run Obsidian ./e2e/
   ```

The suite turns restricted mode off in that vault, reloads, closes and reopens its window, and
attaches the debugger to capture console errors. You can work in other apps while it runs, but
leave that vault's window alone.

### Demo recordings

`mise run demo` re-records `docs/demo.gif` with [VHS](https://github.com/charmbracelet/vhs)
from `demo/demo.tape`, against a throwaway mise and vault and real plugins from GitHub at pinned
versions. It uses `GITHUB_TOKEN`, or `gh auth token` when that is not set, to stay under GitHub's
rate limit.

`mise run demo:obsidian` re-takes `docs/obsidian.png`. Like the Obsidian suite, it needs
Obsidian running and writes only to the suite's marked vault, whose plugins and mise files it
replaces.

## License

MIT, see [LICENSE](LICENSE).
