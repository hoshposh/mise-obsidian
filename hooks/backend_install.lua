local http = require("http")
local file = require("file")
local log = require("log")
local registry = require("registry")
local github = require("github")
local releases = require("releases")

-- mise 2026.11.10 has no `checksum` Lua module (documented, but absent), so
-- digests can only be verified on a mise that provides it.
local has_checksum, checksum = pcall(require, "checksum")

-- Order matters only for readability; main.js and manifest.json are required.
local FILES = { "main.js", "manifest.json", "styles.css" }

function PLUGIN:BackendInstall(ctx)
    local repo = registry.resolve_repo(ctx.tool)
    local version = ctx.version
    local rel = releases.find_release(github.releases(repo), version)
    if not rel then
        error("release " .. version .. " not found in " .. repo, 0)
    end

    local assets = releases.pick_assets(rel)
    if not assets["main.js"] or not assets["manifest.json"] then
        error("release " .. version .. " of " .. repo .. " has no main.js/manifest.json", 0)
    end

    for _, name in ipairs(FILES) do
        local asset = assets[name]
        if asset then
            local path = file.join_path(ctx.install_path, name)
            http.download_file({
                url = asset.browser_download_url,
                headers = { ["User-Agent"] = "mise-obsidian" },
            }, path)
            if type(asset.digest) == "string" and asset.digest ~= "" then
                if has_checksum then
                    checksum.verify(path, asset.digest)
                else
                    log.debug("mise has no checksum module; not verifying " .. name .. " against " .. asset.digest)
                end
            end
        end
    end
    return {}
end
