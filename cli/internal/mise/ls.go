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
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		return strings.EqualFold(a, b)
	}
	return a == b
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
