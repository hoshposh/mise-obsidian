// Package vault provides primitives for working with an Obsidian vault.
package vault

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// ErrNotVault is returned when a path is not an Obsidian vault.
var ErrNotVault = errors.New("not an Obsidian vault (no .obsidian directory)")

// Vault is an opened Obsidian vault. Root is absolute and symlink-evaluated.
type Vault struct {
	Root string
}

// Open resolves path and verifies it contains a .obsidian directory.
func Open(path string) (*Vault, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("resolve vault path %q: %w", path, err)
	}
	root, err := filepath.EvalSymlinks(abs)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("%s: %w", path, ErrNotVault)
		}
		return nil, fmt.Errorf("resolve vault path %q: %w", path, err)
	}
	info, err := os.Stat(filepath.Join(root, ".obsidian"))
	if err != nil || !info.IsDir() {
		return nil, fmt.Errorf("%s: %w", path, ErrNotVault)
	}
	return &Vault{Root: root}, nil
}

// PluginDir returns the directory of the plugin with the given id.
func (v *Vault) PluginDir(id string) string {
	return filepath.Join(v.Root, ".obsidian", "plugins", id)
}
