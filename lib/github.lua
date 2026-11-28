-- GitHub releases API client.
local http = require("http")
local json = require("json")

local M = {}

local PER_PAGE = 100
local MAX_PAGES = 10

local function api_base()
    local base = os.getenv("MISE_OBSIDIAN_GITHUB_API")
    if base == nil or base == "" then
        base = "https://api.github.com"
    end
    return (base:gsub("/+$", ""))
end

local function headers()
    local h = {
        ["User-Agent"] = "mise-obsidian",
        ["Accept"] = "application/vnd.github+json",
    }
    local token = os.getenv("GITHUB_TOKEN")
    if token == nil or token == "" then
        token = os.getenv("GH_TOKEN")
    end
    if token ~= nil and token ~= "" then
        h["Authorization"] = "Bearer " .. token
    end
    return h
end

-- All releases of repo ("owner/name"), newest first as GitHub lists them.
function M.releases(repo)
    local all = {}
    for page = 1, MAX_PAGES do
        local url = api_base() .. "/repos/" .. repo .. "/releases?per_page=" .. PER_PAGE .. "&page=" .. page
        local resp = http.get({ url = url, headers = headers() })
        local code = resp.status_code
        if code == 403 or code == 429 then
            error("GitHub API rate limit or access denied for " .. repo .. " (HTTP " .. code
                .. "). Set GITHUB_TOKEN to raise the limit.", 0)
        end
        if code == 404 then
            error("GitHub repo not found: " .. repo, 0)
        end
        if code ~= 200 then
            error("GitHub releases request for " .. repo .. " failed (HTTP " .. tostring(code) .. ")", 0)
        end
        local ok, rels = pcall(json.decode, resp.body)
        if not ok or type(rels) ~= "table" then
            error("GitHub returned an unreadable releases list for " .. repo, 0)
        end
        for _, rel in ipairs(rels) do
            table.insert(all, rel)
        end
        if #rels < PER_PAGE then
            break
        end
    end
    return all
end

return M
