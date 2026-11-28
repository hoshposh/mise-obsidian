-- Pure helpers over GitHub release objects (as decoded from the releases API).
local M = {}

-- The only files an Obsidian plugin release ships; main.js and manifest.json are required.
local RELEASE_FILES = { "main.js", "manifest.json", "styles.css" }

-- "v1.2.3" -> "1.2.3"
function M.strip_v(tag)
    return (tag:gsub("^v", ""))
end

local function is_draft(rel)
    return rel.draft == true
end

-- GitHub lists releases newest first; mise wants oldest first.
function M.to_versions(rels, want_pre)
    local versions = {}
    for i = #rels, 1, -1 do
        local rel = rels[i]
        if not is_draft(rel) and (want_pre or rel.prerelease ~= true) and type(rel.tag_name) == "string" then
            local v = { version = M.strip_v(rel.tag_name) }
            if type(rel.created_at) == "string" then
                v.created_at = rel.created_at
            end
            table.insert(versions, v)
        end
    end
    return versions
end

-- The non-draft release tagged version or "v"..version (pre-releases included).
function M.find_release(rels, version)
    for _, rel in ipairs(rels) do
        if not is_draft(rel) and (rel.tag_name == version or rel.tag_name == "v" .. version) then
            return rel
        end
    end
    return nil
end

-- { ["main.js"] = asset, ... } for the release files present in rel.
function M.pick_assets(rel)
    local wanted = {}
    for _, name in ipairs(RELEASE_FILES) do
        wanted[name] = true
    end
    local picked = {}
    if type(rel.assets) == "table" then
        for _, asset in ipairs(rel.assets) do
            if type(asset) == "table" and wanted[asset.name] then
                picked[asset.name] = asset
            end
        end
    end
    return picked
end

return M
