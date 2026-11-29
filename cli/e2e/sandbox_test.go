//go:build e2e

package e2e

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// binDir holds the obsidian-mise binary built by TestMain. It is prepended to
// the sandbox PATH so mise hooks can run it.
var binDir string

// binPath is the obsidian-mise binary inside binDir.
var binPath string

func TestMain(m *testing.M) {
	os.Exit(runTests(m))
}

func runTests(m *testing.M) int {
	dir, err := os.MkdirTemp("", "obsidian-mise-e2e-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer os.RemoveAll(dir)
	exe := "obsidian-mise"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	build := exec.Command("go", "build", "-o", filepath.Join(dir, exe), "./cmd/obsidian-mise")
	build.Dir = ".."
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "build obsidian-mise: %v\n%s", err, out)
		return 1
	}
	binDir, binPath = dir, filepath.Join(dir, exe)
	return m.Run()
}

// Sandbox runs the real mise with its data, cache, state and global config
// confined to a temp dir, the obsidian backend linked from this repo, and the
// backend pointed at a Fixture.
type Sandbox struct {
	t    *testing.T
	root string
	env  map[string]string
}

func newSandbox(t *testing.T, f *Fixture) *Sandbox {
	t.Helper()
	if _, err := exec.LookPath("mise"); err != nil {
		t.Skip("mise not on PATH")
	}
	root := t.TempDir()
	// Resolve symlinks (macOS /var -> /private/var) so paths match what mise reports.
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	for _, d := range []string{"data", "cache", "state"} {
		if err := os.Mkdir(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	globalConfig := filepath.Join(root, "global-config.toml")
	if err := os.WriteFile(globalConfig, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	s := &Sandbox{t: t, root: root, env: map[string]string{
		"MISE_DATA_DIR":               filepath.Join(root, "data"),
		"MISE_CACHE_DIR":              filepath.Join(root, "cache"),
		"MISE_STATE_DIR":              filepath.Join(root, "state"),
		"MISE_GLOBAL_CONFIG_FILE":     globalConfig,
		"MISE_CEILING_PATHS":          root,
		"MISE_TRUSTED_CONFIG_PATHS":   root,
		"MISE_OBSIDIAN_REGISTRY_BASE": f.URL(),
		"MISE_OBSIDIAN_GITHUB_API":    f.URL(),
		"MISE_LOCKFILE":               "1",
		"PATH":                        binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
		"GITHUB_TOKEN":                "",
		"GH_TOKEN":                    "",
	}}
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, stderr, err := s.Mise(root, "plugins", "link", "--force", "obsidian", repoRoot); err != nil {
		t.Fatalf("mise plugins link: %v\n%s", err, stderr)
	}
	return s
}

// AdoptVault lets mise use a vault outside the sandbox root (the Obsidian
// suite's registered vault): it trusts dir's config and stops mise's config
// search at dir's parent.
func (s *Sandbox) AdoptVault(dir string) {
	sep := string(os.PathListSeparator)
	s.env["MISE_TRUSTED_CONFIG_PATHS"] += sep + dir
	s.env["MISE_CEILING_PATHS"] += sep + filepath.Dir(dir)
}

// SetEnv sets an environment variable for subsequent Mise calls.
func (s *Sandbox) SetEnv(k, v string) { s.env[k] = v }

// NewVault creates <root>/<name>/.obsidian/ and writes miseToml as its mise.toml.
func (s *Sandbox) NewVault(name, miseToml string) string {
	s.t.Helper()
	dir := filepath.Join(s.root, name)
	if err := os.MkdirAll(filepath.Join(dir, ".obsidian"), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mise.toml"), []byte(miseToml), 0o644); err != nil {
		s.t.Fatal(err)
	}
	return dir
}

// Mise runs mise with args in dir under the sandbox environment.
func (s *Sandbox) Mise(dir string, args ...string) (stdout, stderr string, err error) {
	s.t.Helper()
	cmd := exec.Command("mise", args...)
	cmd.Dir = dir
	cmd.Env = s.environ()
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	err = cmd.Run()
	return out.String(), errb.String(), err
}

// environ is the parent environment minus any inherited mise state, plus the
// sandbox overrides.
func (s *Sandbox) environ() []string {
	var env []string
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if _, overridden := s.env[k]; overridden {
			continue
		}
		if runtime.GOOS == "windows" && strings.EqualFold(k, "PATH") {
			continue // the sandbox sets PATH; Windows spells it "Path"
		}
		if strings.HasPrefix(k, "MISE_") || strings.HasPrefix(k, "__MISE_") {
			continue
		}
		env = append(env, kv)
	}
	for k, v := range s.env {
		env = append(env, k+"="+v)
	}
	return env
}
