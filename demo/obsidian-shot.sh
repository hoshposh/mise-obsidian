#!/usr/bin/env bash
# Saves docs/obsidian.png: Obsidian's Community plugins settings after a sync
# of the plugins demo/record.sh ends with. Run with `mise run demo:obsidian`.
#
# Needs Obsidian 1.12 or later running with its CLI turned on, and the vault
# the Obsidian e2e suite owns (mise-e2e-vault, or OBSIDIAN_E2E_VAULT). It only
# writes to a vault holding the suite's marker file; run that suite once to
# adopt a fresh vault. It replaces the vault's plugins and mise files.
set -euo pipefail
cd "$(dirname "$0")/.."
out=$PWD/docs/obsidian.png
name=${OBSIDIAN_E2E_VAULT:-mise-e2e-vault}

ob() { timeout 20 obsidian "vault=$name" "$@"; }
# js prints the JSON value of expr, evaluated in the vault's window.
js() {
  local res
  res=$(ob eval "code=JSON.stringify($1)") || return 1
  [[ $res == "=> "* ]] || return 1
  printf '%s\n' "${res#=> }"
}
# jsstr prints $1 as a JavaScript string literal.
jsstr() { python3 -c 'import json, sys; print(json.dumps(sys.argv[1]))' "$1"; }
# wait_for polls expr until it is true.
wait_for() {
  for _ in $(seq 150); do
    [ "$(js "$1" 2>/dev/null)" = true ] && return
    sleep 0.2
  done
  echo "timed out waiting for: $1" >&2
  exit 1
}

# Without a running app, `obsidian` launches it instead of answering.
sock=${XDG_RUNTIME_DIR:-$HOME}/.obsidian-cli.sock
[ -S "$sock" ] || { echo "Obsidian is not running (no $sock)." >&2; exit 1; }

vault=$(ob vault info=path)
[ -f "$vault/.mise-e2e-vault" ] || {
  echo "$vault has no .mise-e2e-vault marker; run the Obsidian e2e suite once to adopt it." >&2
  exit 1
}
[ "$(ob plugins:restrict)" = off ] || { echo "Turn off restricted mode in $name." >&2; exit 1; }

# Clear the vault's plugins with its window closed: with it open, Obsidian
# writes its in-memory plugin list back to community-plugins.json.
source demo/sandbox.sh
closed=$DEMO_ROOT/closed
ob eval "code=window.addEventListener('unload', () => require('fs').writeFileSync($(jsstr "$closed"), '')); setTimeout(() => window.close(), 100); true" >/dev/null
for _ in $(seq 75); do [ -e "$closed" ] && break; sleep 0.2; done
[ -e "$closed" ] || { echo "the vault window did not close" >&2; exit 1; }
sleep 0.5
rm -rf "$vault/mise.toml" "$vault/mise.lock" "$vault/.obsidian/plugins" \
  "$vault/.obsidian/community-plugins.json" "$vault/.obsidian/mise-managed.json"
wait_for "app.workspace.layoutReady" # any CLI call reopens the vault

export MISE_TRUSTED_CONFIG_PATHS="$MISE_TRUSTED_CONFIG_PATHS:$vault"
export MISE_CEILING_PATHS="$MISE_CEILING_PATHS:$(dirname "$vault")"
cat >"$vault/mise.toml" <<'TOML'
[tools]
"obsidian:dataview" = "0.5.68"
"obsidian:templater-obsidian" = "2.27.0"
"obsidian:calendar" = "1.5.10"

[hooks]
postinstall = "obsidian-mise sync"
TOML
: >"$vault/mise.lock"
(cd "$vault" && MISE_QUIET=1 mise install)

ob eval "code=window.__miseDemoStale = true" >/dev/null
ob reload >/dev/null
wait_for "window.__miseDemoStale !== true && app.workspace.layoutReady"
wait_for "['dataview', 'templater-obsidian', 'calendar'].every(id => app.plugins.plugins[id]?._loaded)"

ob eval "code=app.setting.open(); app.setting.openTabById('community-plugins'); true" >/dev/null
# In a popout, the tab's elements live in the Settings window's document.
wait_for "app.setting.activeTab?.id === 'community-plugins' && ['Calendar v', 'Dataview v', 'Templater v'].every(n => [...app.setting.activeTab.containerEl.querySelectorAll('.setting-item-name')].some(e => e.textContent.startsWith(n)))"
sleep 0.5 # let the toggles finish animating

# Obsidian 1.15 opens Settings in a window of its own, which a capture of the
# vault's window misses.
popout=$(js "!!app.setting.popout")
if [ "$popout" = true ]; then
  ob eval "code=(async () => {
    const prefix = 'Settings - ' + app.vault.getName() + ' - ';
    const win = require('@electron/remote').BrowserWindow.getAllWindows().find(w => w.getTitle().startsWith(prefix));
    if (!win) throw new Error('no window titled ' + prefix);
    const img = await win.webContents.capturePage();
    require('fs').writeFileSync($(jsstr "$out"), img.toPNG());
    return true;
  })()" >/dev/null
else
  ob dev:screenshot "path=$out" >/dev/null
fi
ob eval "code=app.setting.close(); true" >/dev/null
echo "wrote $out"
