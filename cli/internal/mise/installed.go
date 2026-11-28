package mise

import (
	"encoding/json"
	"errors"
	"fmt"
)

// InstalledTool is one entry of MISE_INSTALLED_TOOLS, which mise sets for
// postinstall hooks: the tools the running command installs (or found already
// installed). mise writes the config and mise.lock only after the hook, so
// these versions can be newer than what `mise ls` resolves during the hook.
type InstalledTool struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	InstallPath string `json:"install_path"`
}

// ParseInstalledTools decodes the JSON array in MISE_INSTALLED_TOOLS. An
// empty array yields a non-nil empty slice. Every entry needs a name, version
// and install_path.
func ParseInstalledTools(s string) ([]InstalledTool, error) {
	var tools []InstalledTool
	if err := json.Unmarshal([]byte(s), &tools); err != nil {
		return nil, fmt.Errorf("parse MISE_INSTALLED_TOOLS: %w", err)
	}
	if tools == nil {
		return nil, errors.New("parse MISE_INSTALLED_TOOLS: not a JSON array")
	}
	for i, tool := range tools {
		if tool.Name == "" || tool.Version == "" || tool.InstallPath == "" {
			return nil, fmt.Errorf("parse MISE_INSTALLED_TOOLS: entry %d lacks name, version or install_path", i)
		}
	}
	return tools, nil
}
