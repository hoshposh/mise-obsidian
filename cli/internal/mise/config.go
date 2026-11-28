// Package mise reads a vault's mise configuration and lock file.
package mise

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// configPatterns are matched against file names in the vault root. The
// wildcard patterns also cover mise.local.toml and .mise.local.toml.
var configPatterns = []string{"mise.toml", ".mise.toml", "mise.*.toml", ".mise.*.toml"}

// ConfigFiles returns the mise config files that exist directly in vaultRoot,
// each once, sorted by path.
func ConfigFiles(vaultRoot string) ([]string, error) {
	entries, err := os.ReadDir(vaultRoot)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		for _, p := range configPatterns {
			if ok, _ := filepath.Match(p, e.Name()); ok {
				files = append(files, filepath.Join(vaultRoot, e.Name()))
				break
			}
		}
	}
	sort.Strings(files)
	return files, nil
}

// DeclaredTools returns the keys of the [tools] table, across all config files
// in vaultRoot, that start with backend + ":".
func DeclaredTools(vaultRoot, backend string) (map[string]bool, error) {
	files, err := ConfigFiles(vaultRoot)
	if err != nil {
		return nil, err
	}
	return DeclaredToolsIn(files, backend)
}

// DeclaredToolsIn is DeclaredTools restricted to the given config files.
func DeclaredToolsIn(files []string, backend string) (map[string]bool, error) {
	prefix := backend + ":"
	declared := map[string]bool{}
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		var doc struct {
			Tools map[string]any `toml:"tools"`
		}
		if err := toml.Unmarshal(data, &doc); err != nil {
			return nil, fmt.Errorf("parse %s: %w", f, err)
		}
		for key := range doc.Tools {
			if strings.HasPrefix(key, prefix) {
				declared[key] = true
			}
		}
	}
	return declared, nil
}
