package vault

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// RecordEntry describes one plugin installed by sync.
type RecordEntry struct {
	Tool    string            `json:"tool"`
	Version string            `json:"version"`
	Files   map[string]string `json:"files"`
}

// Record is the content of .obsidian/mise-managed.json.
type Record struct {
	Version int                    `json:"version"`
	Plugins map[string]RecordEntry `json:"plugins"`
}

func (v *Vault) recordPath() string {
	return filepath.Join(v.Root, ".obsidian", "mise-managed.json")
}

// LoadRecord reads mise-managed.json. A missing file yields an empty version-1
// record. Invalid JSON or an unsupported version is an error; the file is
// never modified.
func (v *Vault) LoadRecord() (Record, error) {
	path := v.recordPath()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Record{Version: 1, Plugins: map[string]RecordEntry{}}, nil
	}
	if err != nil {
		return Record{}, err
	}
	var r Record
	if err := json.Unmarshal(b, &r); err != nil {
		return Record{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if r.Version != 1 {
		return Record{}, fmt.Errorf("%s: unsupported version %d (want 1)", path, r.Version)
	}
	if r.Plugins == nil {
		r.Plugins = map[string]RecordEntry{}
	}
	return r, nil
}

// SaveRecord atomically writes r to mise-managed.json, 2-space indented.
func (v *Vault) SaveRecord(r Record) error {
	return writeJSONAtomic(v.recordPath(), r)
}
