#!/usr/bin/env bash
# Records docs/demo.gif from demo/demo.tape against a throwaway mise and vault.
# Plugins come from GitHub at pinned versions, so a re-record shows the same
# plugins and versions. Run with `mise run demo`.
set -euo pipefail
cd "$(dirname "$0")/.."

source demo/sandbox.sh

cat >"$DEMO_VAULT/mise.toml" <<'TOML'
[tools]
"obsidian:dataview" = "0.5.67"
"obsidian:templater-obsidian" = "2.27.0"
"obsidian:calendar" = "1.5.10"

[hooks]
postinstall = "obsidian-mise sync"
TOML
: >"$DEMO_VAULT/mise.lock"

vhs demo/demo.tape
