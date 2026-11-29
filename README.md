# mise-obsidian

Manage the plugins in an Obsidian vault with [mise](https://mise.jdx.dev). The vault is the
project: a `mise.toml` at the vault root lists the plugins it uses, and mise installs, pins and
updates them like any other tool.

It covers official community plugins (`obsidian:dataview`) and GitHub-only plugins that would
otherwise need BRAT (`obsidian:github:owner/repo`).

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
- **Reload Obsidian after a sync that changed plugins.** `obsidian-mise` prints a reminder.
  Syncing while the vault is open in Obsidian is safe: Obsidian doesn't pick up the new plugins
  until you reload it (or reopen the vault), and changing settings in the meantime does not
  overwrite the `community-plugins.json` the sync wrote. Reload before turning community
  plugins on or off, though, so Obsidian is working from the updated list.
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

## License

MIT, see [LICENSE](LICENSE).
