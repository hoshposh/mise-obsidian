# Sourced by demo/record.sh. Sets up a throwaway mise (data, cache, state and
# global config in a temp dir, like the e2e Sandbox) with the obsidian backend
# linked from this repo and obsidian-mise built from it, plus an empty vault.
# Exports DEMO_ROOT and DEMO_VAULT.

repo=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
DEMO_ROOT=$(mktemp -d -t obsidian-mise-demo-XXXXXX)
trap 'rm -rf "$DEMO_ROOT"' EXIT
mkdir -p "$DEMO_ROOT"/{data,cache,state,config,bin}
: >"$DEMO_ROOT/global-config.toml"

(cd "$repo/cli" && go build -o "$DEMO_ROOT/bin/obsidian-mise" ./cmd/obsidian-mise)

# Drop mise state inherited from the caller (mise run sets MISE_* too).
while read -r v; do unset "$v"; done < <(compgen -e | grep -E '^(__)?MISE_')

export MISE_DATA_DIR="$DEMO_ROOT/data"
export MISE_CACHE_DIR="$DEMO_ROOT/cache"
export MISE_STATE_DIR="$DEMO_ROOT/state"
export MISE_GLOBAL_CONFIG_FILE="$DEMO_ROOT/global-config.toml"
export MISE_CONFIG_DIR="$DEMO_ROOT/config"
export MISE_CEILING_PATHS="$DEMO_ROOT"
export MISE_TRUSTED_CONFIG_PATHS="$DEMO_ROOT"
export MISE_LOCKFILE=1
export PATH="$DEMO_ROOT/bin:$PATH"

# Every run starts with an empty cache, so unauthenticated runs hit GitHub's
# 60-requests-an-hour limit after a few takes.
if [ -z "${GITHUB_TOKEN:-}" ] && command -v gh >/dev/null && token=$(gh auth token 2>/dev/null); then
  export GITHUB_TOKEN=$token
fi
unset token

(cd "$DEMO_ROOT" && mise plugins link --force obsidian "$repo" >/dev/null)

export DEMO_ROOT
export DEMO_VAULT="$DEMO_ROOT/My Vault"
mkdir -p "$DEMO_VAULT/.obsidian"
