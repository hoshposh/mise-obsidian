local registry = require("registry")
local github = require("github")
local releases = require("releases")

function PLUGIN:BackendListVersions(ctx)
    local opts = ctx.options or {}
    local want_pre = opts.prerelease == true or opts.prerelease == "true"
    local repo = registry.resolve_repo(ctx.tool)
    return { versions = releases.to_versions(github.releases(repo), want_pre) }
end
