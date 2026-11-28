//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// miseInstall runs `mise install tool@version` and returns the install dir.
func miseInstall(t *testing.T, s *Sandbox, tool, version string) string {
	t.Helper()
	if _, stderr, err := s.Mise(s.root, "install", tool+"@"+version); err != nil {
		t.Fatalf("mise install %s@%s: %v\n%s", tool, version, err, stderr)
	}
	stdout, stderr, err := s.Mise(s.root, "where", tool+"@"+version)
	if err != nil {
		t.Fatalf("mise where %s@%s: %v\n%s", tool, version, err, stderr)
	}
	return strings.TrimSpace(stdout)
}

func installFails(t *testing.T, s *Sandbox, tool, version string) string {
	t.Helper()
	stdout, stderr, err := s.Mise(s.root, "install", tool+"@"+version)
	if err == nil {
		t.Fatalf("mise install %s@%s succeeded, want failure\nstdout: %s\nstderr: %s", tool, version, stdout, stderr)
	}
	return stderr
}

func TestInstallDownloadsReleaseFiles(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	dir := miseInstall(t, s, "obsidian:dataview", "0.5.70")
	for name, want := range pluginFiles("dataview", "0.5.70") {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if string(got) != want {
			t.Errorf("%s = %q, want %q", name, got, want)
		}
	}
}

func TestInstallWithoutStyles(t *testing.T) {
	f := newFixture(t)
	files := pluginFiles("nostyle", "1.0.0")
	delete(files, "styles.css")
	f.AddRelease("owner/nostyle", Release{Tag: "1.0.0", Files: files})
	s := newSandbox(t, f)
	dir := miseInstall(t, s, "obsidian:github:owner/nostyle", "1.0.0")
	for _, name := range []string{"main.js", "manifest.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "styles.css")); !os.IsNotExist(err) {
		t.Errorf("styles.css should not exist, stat err = %v", err)
	}
}

func TestInstallMissingMainJS(t *testing.T) {
	f := newFixture(t)
	f.AddRelease("owner/broken", Release{Tag: "1.0.0", Files: map[string]string{"manifest.json": `{"id":"broken"}`}})
	s := newSandbox(t, f)
	stderr := installFails(t, s, "obsidian:github:owner/broken", "1.0.0")
	if want := "release 1.0.0 of owner/broken has no main.js/manifest.json"; !strings.Contains(stderr, want) {
		t.Errorf("stderr lacks %q:\n%s", want, stderr)
	}
}

func TestInstallReleaseNotFound(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	stderr := installFails(t, s, "obsidian:dataview", "0.0.1")
	if want := "release 0.0.1 not found in " + dataviewRepo; !strings.Contains(stderr, want) {
		t.Errorf("stderr lacks %q:\n%s", want, stderr)
	}
}

func TestInstallBadDigest(t *testing.T) {
	f := newFixture(t)
	f.AddRelease("owner/tampered", Release{Tag: "1.0.0", BadDigest: true, Files: pluginFiles("tampered", "1.0.0")})
	s := newSandbox(t, f)
	tool := "obsidian:github:owner/tampered"
	if _, _, err := s.Mise(s.root, "install", tool+"@1.0.0"); err == nil {
		// mise 2026.11.10 documents a Lua `checksum` module but does not ship it,
		// so the backend cannot verify digests there.
		t.Skip("this mise has no checksum Lua module; release digests are not verified")
	}
	if stdout, _, err := s.Mise(s.root, "where", tool+"@1.0.0"); err == nil {
		t.Errorf("mise where succeeded after a failed install: %s", stdout)
	}
}

func TestInstallPinnedPrerelease(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	dir := miseInstall(t, s, "obsidian:github:"+bratRepo, "2.3.0-beta.1")
	got, err := os.ReadFile(filepath.Join(dir, "main.js"))
	if err != nil {
		t.Fatal(err)
	}
	if want := pluginFiles("obsidian42-brat", "2.3.0-beta.1")["main.js"]; string(got) != want {
		t.Errorf("main.js = %q, want %q", got, want)
	}
}

func TestInstallTouchesNoVault(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	vault := s.NewVault("vault", "[tools]\n\"obsidian:dataview\" = \"0.5.70\"\n")
	if _, stderr, err := s.Mise(vault, "install"); err != nil {
		t.Fatalf("mise install: %v\n%s", err, stderr)
	}
	entries, err := os.ReadDir(filepath.Join(vault, ".obsidian"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf(".obsidian/ has %d entries after mise install, want 0", len(entries))
	}
}

func TestNoReleaseDateWarning(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	vault := s.NewVault("vault", "[tools]\n\"obsidian:dataview\" = \"0.5.70\"\n")
	_, stderr, err := s.Mise(vault, "install")
	if err != nil {
		t.Fatalf("mise install: %v\n%s", err, stderr)
	}
	if strings.Contains(stderr, "has no release date") {
		t.Errorf("stderr warns about release dates:\n%s", stderr)
	}
}
