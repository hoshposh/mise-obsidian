package vaultsync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/hoshposh/mise-obsidian/cli/internal/vault"
)

// removal is one planned deletion of a recorded plugin that is no longer
// declared.
type removal struct {
	id    string
	files []string // recorded release-file names to delete
	// modified is true when a file that exists on disk no longer matches the
	// recorded hash.
	modified bool
}

// planRemovals decides, without writing anything, which recorded plugins to
// remove: those recorded under backend whose tool is not in declared and whose
// id is not being installed or kept by a declared tool (claimed). Entries
// recorded under another backend are left alone, since declared only holds
// this backend's tools. Ids that are not a safe single path component are
// reported and left alone.
func planRemovals(v *vault.Vault, record vault.Record, backend string, declared map[string]bool, claimed map[string]string, res *Result) []removal {
	ids := make([]string, 0, len(record.Plugins))
	for id := range record.Plugins {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var out []removal
	for _, id := range ids {
		rec := record.Plugins[id]
		if !strings.HasPrefix(rec.Tool, backend+":") || declared[rec.Tool] {
			continue
		}
		if _, ok := claimed[id]; ok {
			continue
		}
		if checkPluginID(id) != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("! unsafe plugin id %q in mise-managed.json; not removed", id))
			res.Failed = true
			continue
		}
		r := removal{id: id}
		dir := v.PluginDir(id)
		// Only release-file names are ever deleted, whatever the record says.
		for _, name := range vault.ReleaseFiles {
			want, ok := rec.Files[name]
			if !ok {
				continue
			}
			r.files = append(r.files, name)
			got, err := vault.HashFile(filepath.Join(dir, name))
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil || got != want {
				r.modified = true
			}
		}
		out = append(out, r)
	}
	return out
}

// execute deletes r's recorded release files, then the plugin folder if that
// leaves it empty. Missing files are skipped; anything else in the folder
// (data.json, user files) is left alone.
func (r removal) execute(v *vault.Vault) error {
	dir := v.PluginDir(r.id)
	for _, name := range r.files {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		if err := os.Remove(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}
