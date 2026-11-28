package mise

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Source says which config file requested a tool.
type Source struct {
	Type string `json:"type"`
	Path string `json:"path"`
}

// ToolEntry is one resolved tool version from `mise ls --json`.
type ToolEntry struct {
	Version          string `json:"version"`
	RequestedVersion string `json:"requested_version"`
	InstallPath      string `json:"install_path"`
	Source           Source `json:"source"`
	Installed        bool   `json:"installed"`
	Active           bool   `json:"active"`
}

// Runner lists the tools mise resolves for a directory.
type Runner interface {
	LsCurrent(ctx context.Context, dir string) (map[string][]ToolEntry, error)
}

// ExecRunner runs the mise binary. Bin defaults to "mise".
type ExecRunner struct{ Bin string }

// LsCurrent runs `mise ls --current --json` in dir. mise prints resolution
// warnings to stderr and may exit non-zero while still printing valid JSON, so
// stdout is used whenever it parses, regardless of the exit status.
func (r ExecRunner) LsCurrent(ctx context.Context, dir string) (map[string][]ToolEntry, error) {
	bin := r.Bin
	if bin == "" {
		bin = "mise"
	}
	cmd := exec.CommandContext(ctx, bin, "ls", "--current", "--json")
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()

	tools, parseErr := ParseLs(stdout.Bytes())
	if parseErr == nil {
		return tools, nil
	}
	msg := strings.TrimSpace(stderr.String())
	if runErr != nil {
		return nil, fmt.Errorf("mise ls --current --json (%s): %w: %s", bin, runErr, msg)
	}
	return nil, fmt.Errorf("mise ls --current --json (%s): %w: %s", bin, parseErr, msg)
}

// ParseLs decodes the JSON printed by `mise ls --json`.
func ParseLs(stdout []byte) (map[string][]ToolEntry, error) {
	var tools map[string][]ToolEntry
	if err := json.Unmarshal(stdout, &tools); err != nil {
		return nil, fmt.Errorf("parse mise ls output: %w", err)
	}
	if tools == nil { // stdout was the literal "null"
		tools = map[string][]ToolEntry{}
	}
	return tools, nil
}

// SourceInDir reports whether the config file at sourcePath lives directly in
// dir. Paths are compared after resolving symlinks (falling back to the
// cleaned absolute path), case-insensitively on windows and darwin.
func SourceInDir(sourcePath, dir string) bool {
	a := canonicalDir(filepath.Dir(sourcePath))
	b := canonicalDir(dir)
	if caseInsensitive() {
		return strings.EqualFold(a, b)
	}
	return a == b
}

// SourceUnderDir reports whether the config file at sourcePath lives in dir or
// any directory below it and, if so, returns its path relative to dir. Paths
// are compared as in SourceInDir.
func SourceUnderDir(sourcePath, dir string) (string, bool) {
	src := canonicalFile(sourcePath)
	base := canonicalDir(dir)
	a, b := src, base
	if caseInsensitive() {
		a, b = strings.ToLower(a), strings.ToLower(b)
	}
	if !strings.HasPrefix(a, strings.TrimSuffix(b, string(filepath.Separator))+string(filepath.Separator)) {
		return "", false
	}
	rel, err := filepath.Rel(base, src)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		rel = src
	}
	return rel, true
}

// SamePath reports whether a and b name the same config file, comparing their
// directories as in SourceInDir.
func SamePath(a, b string) bool {
	ca, cb := canonicalFile(a), canonicalFile(b)
	if caseInsensitive() {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

func caseInsensitive() bool {
	return runtime.GOOS == "windows" || runtime.GOOS == "darwin"
}

// canonicalFile resolves p's directory as canonicalDir does and keeps its name.
func canonicalFile(p string) string {
	return filepath.Join(canonicalDir(filepath.Dir(p)), filepath.Base(p))
}

func canonicalDir(p string) string {
	if resolved, err := filepath.EvalSymlinks(p); err == nil {
		return resolved
	}
	if abs, err := filepath.Abs(p); err == nil {
		return filepath.Clean(abs)
	}
	return filepath.Clean(p)
}
