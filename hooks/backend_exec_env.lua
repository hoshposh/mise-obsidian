-- Obsidian plugins are vault files, not executables: nothing goes on PATH.
function PLUGIN:BackendExecEnv(ctx)
    return { env_vars = {} }
end
