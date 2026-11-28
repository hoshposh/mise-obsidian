-- Resolves a tool name to a GitHub repo via the Obsidian community directory.
local http = require("http")
local json = require("json")
local file = require("file")

local M = {}

local CACHE_TTL = 24 * 60 * 60 -- seconds
local CACHE_FILE = "community-plugins.json"
local STAMP_FILE = "community-plugins.fetched"

local function registry_base()
    local base = os.getenv("MISE_OBSIDIAN_REGISTRY_BASE")
    if base == nil or base == "" then
        base = "https://raw.githubusercontent.com/obsidianmd/obsidian-releases/master"
    end
    return (base:gsub("/+$", ""))
end

local function read_file(path)
    local f = io.open(path, "rb")
    if not f then
        return nil
    end
    local content = f:read("*a")
    f:close()
    return content
end

-- Best effort: a failed write only means the next call fetches again.
local function write_file(path, content)
    local f = io.open(path, "wb")
    if not f then
        return false
    end
    local ok = f:write(content)
    f:close()
    return ok ~= nil
end

local function decode_list(body)
    local ok, list = pcall(json.decode, body)
    if ok and type(list) == "table" then
        return list
    end
    return nil
end

local function fetch_list(name)
    local url = registry_base() .. "/" .. name
    local resp = http.get({ url = url, headers = { ["User-Agent"] = "mise-obsidian" } })
    if resp.status_code ~= 200 then
        error("could not fetch the Obsidian community directory " .. url .. " (HTTP " .. tostring(resp.status_code) .. ")", 0)
    end
    local list = decode_list(resp.body)
    if not list then
        error("the Obsidian community directory " .. url .. " is not a JSON list", 0)
    end
    return list, resp.body
end

local function cache_path(name)
    return file.join_path(RUNTIME.cacheDirPath, name)
end

-- The cached community-plugins.json if fetched less than CACHE_TTL ago.
local function cached_plugins()
    local stamp = tonumber(read_file(cache_path(STAMP_FILE)) or "")
    if not stamp then
        return nil
    end
    local age = os.time() - stamp
    if age < 0 or age >= CACHE_TTL then
        return nil
    end
    local body = read_file(cache_path(CACHE_FILE))
    return body and decode_list(body)
end

local function fetch_plugins()
    local list, body = fetch_list(CACHE_FILE)
    if write_file(cache_path(CACHE_FILE), body) then
        write_file(cache_path(STAMP_FILE), tostring(os.time()))
    end
    return list
end

local function find(list, id)
    for _, entry in ipairs(list) do
        if type(entry) == "table" and entry.id == id then
            return entry
        end
    end
    return nil
end

local function repo_of(list, id)
    local entry = find(list, id)
    if entry and type(entry.repo) == "string" then
        return entry.repo
    end
    return nil
end

-- "github:owner/repo" or "owner/repo" -> "owner/repo"; a community plugin id -> its repo.
function M.resolve_repo(tool)
    local gh = tool:match("^github:(.+)$")
    if gh then
        return gh
    end
    if tool:find("/", 1, true) then
        return tool
    end

    local cached = cached_plugins()
    local repo = cached and repo_of(cached, tool)
    if repo then
        return repo
    end
    -- Not cached, stale, or the plugin is newer than the cache: ask the directory.
    repo = repo_of(fetch_plugins(), tool)
    if repo then
        return repo
    end

    local removed = find((fetch_list("community-plugins-removed.json")), tool)
    if removed then
        local reason = type(removed.reason) == "string" and removed.reason or "no reason given"
        error('plugin "' .. tool .. '" was removed from the Obsidian community directory: ' .. reason, 0)
    end
    error('plugin "' .. tool .. '" not found in the Obsidian community directory; '
        .. "for GitHub-only plugins use obsidian:github:owner/repo", 0)
end

return M
