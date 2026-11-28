package mise

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pelletier/go-toml/v2"
)

// LockedTools returns the keys of the tools table in <vaultRoot>/mise.lock.
// exists reports whether the lock file is present.
func LockedTools(vaultRoot string) (tools map[string]bool, exists bool, err error) {
	path := filepath.Join(vaultRoot, "mise.lock")
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]bool{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	// Each tool's value is an array of tables, so decode loosely and use keys only.
	var doc struct {
		Tools map[string]any `toml:"tools"`
	}
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, true, fmt.Errorf("parse %s: %w", path, err)
	}
	tools = make(map[string]bool, len(doc.Tools))
	for key := range doc.Tools {
		tools[key] = true
	}
	return tools, true, nil
}
