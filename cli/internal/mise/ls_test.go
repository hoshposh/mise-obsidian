package mise

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain doubles as the fake mise binary: ExecRunner tests point Bin at
// os.Args[0] with FAKE_MISE_MODE set, which works on every OS.
func TestMain(m *testing.M) {
	switch os.Getenv("FAKE_MISE_MODE") {
	case "warn-empty":
		fmt.Fprintln(os.Stderr, "mise WARN  Failed to resolve tool version list for obsidian:nope")
		fmt.Fprintln(os.Stdout, "{}")
		os.Exit(1)
	case "boom":
		fmt.Fprintln(os.Stderr, "boom")
		os.Exit(1)
	case "args":
		fmt.Fprintf(os.Stdout, `{"args:%s":[]}`, strings.Join(os.Args[1:], "_"))
		os.Exit(0)
	}
	os.Exit(m.Run())
}

const spikeJSON = `{"obsidian:dataview":[{"version":"0.5.70","requested_version":"latest",
"install_path":"/x/installs/obsidian-dataview/0.5.70","source":{"type":"mise.toml","path":"/v/mise.toml"},
"installed":true,"active":true}]}`

func TestParseLs(t *testing.T) {
	got, err := ParseLs([]byte(spikeJSON))
	if err != nil {
		t.Fatal(err)
	}
	entries := got["obsidian:dataview"]
	if len(got) != 1 || len(entries) != 1 {
		t.Fatalf("unexpected result: %+v", got)
	}
	want := ToolEntry{
		Version:          "0.5.70",
		RequestedVersion: "latest",
		InstallPath:      "/x/installs/obsidian-dataview/0.5.70",
		Source:           Source{Type: "mise.toml", Path: "/v/mise.toml"},
		Installed:        true,
		Active:           true,
	}
	if entries[0] != want {
		t.Fatalf("got %+v, want %+v", entries[0], want)
	}
}

func TestParseLsEmptyObject(t *testing.T) {
	got, err := ParseLs([]byte("{}"))
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("got %#v, want empty non-nil map", got)
	}
}

func TestParseLsEmptyInput(t *testing.T) {
	if _, err := ParseLs(nil); err == nil {
		t.Fatal("expected error for empty stdout")
	}
}

func fakeRunner(t *testing.T, mode string) ExecRunner {
	t.Helper()
	t.Setenv("FAKE_MISE_MODE", mode)
	return ExecRunner{Bin: os.Args[0]}
}

func TestExecRunnerUsesStdoutDespiteExitCode(t *testing.T) {
	r := fakeRunner(t, "warn-empty")
	got, err := r.LsCurrent(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("got %+v, want empty", got)
	}
}

func TestExecRunnerInvalidJSONIncludesStderr(t *testing.T) {
	r := fakeRunner(t, "boom")
	_, err := r.LsCurrent(context.Background(), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v, want it to contain stderr %q", err, "boom")
	}
}

func TestExecRunnerPassesArgs(t *testing.T) {
	r := fakeRunner(t, "args")
	got, err := r.LsCurrent(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got["args:ls_--current_--json"]; !ok {
		t.Fatalf("unexpected args: %+v", got)
	}
}

func TestExecRunnerMissingBinary(t *testing.T) {
	r := ExecRunner{Bin: "definitely-not-mise"}
	_, err := r.LsCurrent(context.Background(), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "mise") {
		t.Fatalf("err = %v, want it to mention mise", err)
	}
}

func TestSourceInDirSymlink(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	writeFile(t, filepath.Join(real, "mise.toml"), "")
	if !SourceInDir(filepath.Join(real, "mise.toml"), link) {
		t.Fatal("source in real dir should match dir reached via symlink")
	}
	if !SourceInDir(filepath.Join(link, "mise.toml"), real) {
		t.Fatal("source via symlink should match real dir")
	}
}

func TestSourceInDirParent(t *testing.T) {
	parent := t.TempDir()
	child := filepath.Join(parent, "vault")
	if err := os.Mkdir(child, 0o755); err != nil {
		t.Fatal(err)
	}
	if SourceInDir(filepath.Join(parent, "mise.toml"), child) {
		t.Fatal("source in parent dir must not match child dir")
	}
}

func TestSourceInDirUnresolvable(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	if !SourceInDir(filepath.Join(dir, "mise.toml"), dir) {
		t.Fatal("nonexistent dirs should fall back to cleaned abs path comparison")
	}
}

func TestSourceUnderDir(t *testing.T) {
	parent := t.TempDir()
	vault := filepath.Join(parent, "vault")
	if err := os.MkdirAll(filepath.Join(vault, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(vault, ".config", "mise.toml"), "")
	link := filepath.Join(t.TempDir(), "link")
	symlinked := os.Symlink(vault, link) == nil
	for _, tc := range []struct {
		src, dir string
		rel      string
		ok       bool
	}{
		{filepath.Join(vault, ".config", "mise.toml"), vault, filepath.Join(".config", "mise.toml"), true},
		{filepath.Join(vault, "mise.toml"), vault, "mise.toml", true},
		{filepath.Join(parent, "mise.toml"), vault, "", false},
		{filepath.Join(parent, "vault2", "mise.toml"), vault, "", false},
		{filepath.Join(link, ".config", "mise.toml"), vault, filepath.Join(".config", "mise.toml"), symlinked},
	} {
		rel, ok := SourceUnderDir(tc.src, tc.dir)
		if ok != tc.ok || rel != tc.rel {
			t.Errorf("SourceUnderDir(%q, %q) = %q, %v; want %q, %v", tc.src, tc.dir, rel, ok, tc.rel, tc.ok)
		}
	}
}
