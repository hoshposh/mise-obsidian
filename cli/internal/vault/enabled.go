package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func (v *Vault) enabledPath() string {
	return filepath.Join(v.Root, ".obsidian", "community-plugins.json")
}

// LoadEnabled returns the ids in community-plugins.json, in file order.
// A missing file yields an empty slice. Invalid JSON is an error; the file
// is never modified.
func (v *Vault) LoadEnabled() ([]string, error) {
	path := v.enabledPath()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := json.Unmarshal(b, &ids); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	if ids == nil {
		ids = []string{}
	}
	return ids, nil
}

// SaveEnabled atomically writes ids to community-plugins.json as a
// 2-space-indented JSON array, preserving order.
func (v *Vault) SaveEnabled(ids []string) error {
	if ids == nil {
		ids = []string{}
	}
	return writeJSONAtomic(v.enabledPath(), ids)
}

// writeJSONAtomic marshals val with 2-space indent and a trailing newline,
// then writes it atomically to path.
func writeJSONAtomic(path string, val any) error {
	b, err := json.MarshalIndent(val, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(b, '\n'))
}
