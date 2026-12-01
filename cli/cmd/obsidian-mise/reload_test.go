package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hoshposh/mise-obsidian/cli/internal/obsidian"
)

const (
	wantUnsupported = "! --reload-obsidian is only supported on Linux; reload Obsidian yourself\n"
	wantReloaded    = "Reloaded Obsidian (vault v).\n"
)

func lastLine(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return lines[len(lines)-1]
}

func TestReloadFlagSuccess(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	rl := &fakeReloader{name: "v"}
	code, out, errOut := runCLIWith(t, m, rl, "sync", "--reload-obsidian", "--vault", root)
	if code != 0 || errOut != "" {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if !strings.HasSuffix(out, wantReloaded) || strings.Contains(out, wantReload) {
		t.Fatalf("stdout = %q, want it to end with %q and lack the reminder", out, wantReloaded)
	}
	if len(rl.roots) != 1 || rl.roots[0] != root {
		t.Fatalf("reloaded roots = %q, want [%s]", rl.roots, root)
	}
}

func TestReloadFlagRelativeVaultIsAbsolute(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	t.Chdir(filepath.Dir(root))
	rl := &fakeReloader{name: "v"}
	if code, _, errOut := runCLIWith(t, m, rl, "sync", "--reload-obsidian", "--vault", filepath.Base(root)); code != 0 {
		t.Fatalf("code=%d stderr=%q", code, errOut)
	}
	if len(rl.roots) != 1 || !filepath.IsAbs(rl.roots[0]) {
		t.Fatalf("reloaded roots = %q, want one absolute path", rl.roots)
	}
}

func TestReloadFlagNotChanged(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	if code, _, errOut := runCLI(t, m, "sync", "--vault", root); code != 0 {
		t.Fatalf("first sync: code=%d stderr=%q", code, errOut)
	}
	rl := &fakeReloader{name: "v"}
	code, out, _ := runCLIWith(t, m, rl, "sync", "--reload-obsidian", "--vault", root)
	if code != 0 || len(rl.roots) != 0 || strings.Contains(out, wantReload) {
		t.Fatalf("code=%d roots=%q stdout=%q", code, rl.roots, out)
	}
}

func TestReloadFlagDryRun(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	rl := &fakeReloader{name: "v"}
	code, _, _ := runCLIWith(t, m, rl, "sync", "--reload-obsidian", "--dry-run", "--vault", root)
	if code != 0 || len(rl.roots) != 0 {
		t.Fatalf("code=%d roots=%q", code, rl.roots)
	}
}

func TestReloadFlagFatalError(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	if err := os.Remove(filepath.Join(root, "mise.lock")); err != nil {
		t.Fatal(err)
	}
	rl := &fakeReloader{name: "v"}
	code, _, _ := runCLIWith(t, m, rl, "sync", "--reload-obsidian", "--vault", root)
	if code != 1 || len(rl.roots) != 0 {
		t.Fatalf("code=%d roots=%q", code, rl.roots)
	}
}

func TestReloadFlagPartialFailureReloads(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a", "obsidian:b"}, "obsidian:b")
	rl := &fakeReloader{name: "v"}
	code, out, _ := runCLIWith(t, m, rl, "sync", "--reload-obsidian", "--vault", root)
	if code != 1 || len(rl.roots) != 1 || !strings.HasSuffix(out, wantReloaded) {
		t.Fatalf("code=%d roots=%q stdout=%q", code, rl.roots, out)
	}
}

func TestReloadFlagUnsupported(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	rl := &fakeReloader{err: obsidian.ErrUnsupported}
	code, out, errOut := runCLIWith(t, m, rl, "sync", "--reload-obsidian", "--vault", root)
	if code != 0 || errOut != wantUnsupported || lastLine(out) != wantReload {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestReloadFlagQuietSkips(t *testing.T) {
	for _, skip := range []error{obsidian.ErrNotRunning, obsidian.ErrVaultNotOpen} {
		t.Run(skip.Error(), func(t *testing.T) {
			root, m := newVault(t, []string{"obsidian:a"})
			rl := &fakeReloader{err: skip}
			code, out, errOut := runCLIWith(t, m, rl, "sync", "--reload-obsidian", "--vault", root)
			if code != 0 || errOut != "" || lastLine(out) != wantReload {
				t.Fatalf("code=%d stdout=%q stderr=%q", code, out, errOut)
			}
		})
	}
}

func TestReloadFlagOtherError(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	boom := errors.New(`exec: "obsidian": executable file not found in $PATH`)
	rl := &fakeReloader{err: boom}
	code, out, errOut := runCLIWith(t, m, rl, "sync", "--reload-obsidian", "--vault", root)
	want := "! could not reload Obsidian: " + boom.Error() + "; reload it yourself\n"
	if code != 0 || errOut != want || lastLine(out) != wantReload {
		t.Fatalf("code=%d stdout=%q stderr=%q, want stderr %q", code, out, errOut, want)
	}
}

func TestNoReloadFlagUnchanged(t *testing.T) {
	root, m := newVault(t, []string{"obsidian:a"})
	code, out, _ := runCLI(t, m, "sync", "--vault", root) // failReloader: any reload fails the test
	if code != 0 || lastLine(out) != wantReload {
		t.Fatalf("code=%d stdout=%q", code, out)
	}
}
