//go:build e2e

package e2e

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	dataviewRepo = "blacksmithgu/obsidian-dataview"
	bratRepo     = "TfTHacker/obsidian42-brat"
)

func pluginFiles(id, version string) map[string]string {
	return map[string]string{
		"main.js":       "// " + id + " " + version + "\n",
		"manifest.json": `{"id":"` + id + `","version":"` + version + `"}`,
		"styles.css":    "/* " + id + " " + version + " */\n",
	}
}

// versionsFixture serves dataview (community plugin, 0.5.68 and 0.5.70) and
// BRAT (GitHub-only: 2.2.0, pre-release 2.3.0-beta.1, draft 9.9.9).
func versionsFixture(t *testing.T) *Fixture {
	f := newFixture(t)
	f.AddPlugin("dataview", dataviewRepo)
	f.AddRelease(dataviewRepo, Release{Tag: "0.5.68", CreatedAt: "2024-11-01T00:00:00Z", Files: pluginFiles("dataview", "0.5.68")})
	f.AddRelease(dataviewRepo, Release{Tag: "0.5.70", CreatedAt: "2025-03-01T00:00:00Z", Files: pluginFiles("dataview", "0.5.70")})
	f.AddRelease(bratRepo, Release{Tag: "2.2.0", CreatedAt: "2025-01-01T00:00:00Z", Files: pluginFiles("obsidian42-brat", "2.2.0")})
	f.AddRelease(bratRepo, Release{Tag: "2.3.0-beta.1", Prerelease: true, CreatedAt: "2025-02-01T00:00:00Z", Files: pluginFiles("obsidian42-brat", "2.3.0-beta.1")})
	f.AddRelease(bratRepo, Release{Tag: "9.9.9", Draft: true, CreatedAt: "2025-04-01T00:00:00Z", Files: pluginFiles("obsidian42-brat", "9.9.9")})
	return f
}

func lsRemote(t *testing.T, s *Sandbox, tool string) []string {
	t.Helper()
	stdout, stderr, err := s.Mise(s.root, "ls-remote", tool)
	if err != nil {
		t.Fatalf("mise ls-remote %s: %v\n%s", tool, err, stderr)
	}
	return strings.Fields(stdout)
}

func TestLsRemoteCommunityPlugin(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	got := lsRemote(t, s, "obsidian:dataview")
	if want := []string{"0.5.68", "0.5.70"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ls-remote = %q, want %q", got, want)
	}
}

func TestLsRemoteGithubSkipsPreAndDraft(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	got := lsRemote(t, s, "obsidian:github:"+bratRepo)
	if want := []string{"2.2.0"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("ls-remote = %q, want %q", got, want)
	}
}

func TestLsRemotePaginates(t *testing.T) {
	f := newFixture(t)
	var want []string
	for i := range 150 {
		v := "1.0." + strconv.Itoa(i)
		want = append(want, v)
		f.AddRelease("owner/many", Release{Tag: "v" + v, Files: pluginFiles("many", v)})
	}
	s := newSandbox(t, f)
	got := lsRemote(t, s, "obsidian:github:owner/many")
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ls-remote returned %d versions (%q...), want %d oldest first", len(got), got[:min(3, len(got))], len(want))
	}
}

func TestRegistryCached(t *testing.T) {
	f := versionsFixture(t)
	f.AddPlugin("obsidian42-brat", bratRepo)
	s := newSandbox(t, f)
	lsRemote(t, s, "obsidian:dataview")
	lsRemote(t, s, "obsidian:obsidian42-brat")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.registryFetches != 1 {
		t.Fatalf("community-plugins.json fetched %d times, want 1 (cached)", f.registryFetches)
	}
}

func currentVersion(t *testing.T, s *Sandbox, vault, tool string) string {
	t.Helper()
	stdout, stderr, err := s.Mise(vault, "ls", "--current", "--json")
	if err != nil {
		t.Fatalf("mise ls --current --json: %v\n%s", err, stderr)
	}
	var out map[string][]struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal([]byte(stdout), &out); err != nil {
		t.Fatalf("parse mise ls output: %v\n%s", err, stdout)
	}
	entries := out[tool]
	if len(entries) != 1 {
		t.Fatalf("mise ls --current: %s has %d entries\nstdout: %s\nstderr: %s", tool, len(entries), stdout, stderr)
	}
	return entries[0].Version
}

func TestPrereleaseOption(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	tool := "obsidian:github:" + bratRepo
	pre := s.NewVault("pre", `[tools]
"`+tool+`" = { version = "latest", prerelease = true }
`)
	stable := s.NewVault("stable", `[tools]
"`+tool+`" = "latest"
`)
	if got := currentVersion(t, s, pre, tool); got != "2.3.0-beta.1" {
		t.Errorf("vault with prerelease = true resolved %q, want 2.3.0-beta.1", got)
	}
	if got := currentVersion(t, s, stable, tool); got != "2.2.0" {
		t.Errorf("vault without prerelease resolved %q, want 2.2.0", got)
	}
}

func lsRemoteFails(t *testing.T, s *Sandbox, tool string) string {
	t.Helper()
	stdout, stderr, err := s.Mise(s.root, "ls-remote", tool)
	if err == nil {
		t.Fatalf("mise ls-remote %s succeeded, want failure\nstdout: %s\nstderr: %s", tool, stdout, stderr)
	}
	return stderr
}

func TestUnknownPlugin(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	stderr := lsRemoteFails(t, s, "obsidian:nope")
	for _, want := range []string{`plugin "nope" not found in the Obsidian community directory`, "obsidian:github:owner/repo"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
}

func TestRemovedPlugin(t *testing.T) {
	f := versionsFixture(t)
	f.RemovePlugin("gone", "malware")
	s := newSandbox(t, f)
	stderr := lsRemoteFails(t, s, "obsidian:gone")
	for _, want := range []string{`plugin "gone" was removed from the Obsidian community directory`, "malware"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
}

func TestRepoNotFound(t *testing.T) {
	s := newSandbox(t, versionsFixture(t))
	stderr := lsRemoteFails(t, s, "obsidian:github:owner/missing")
	if want := "GitHub repo not found: owner/missing"; !strings.Contains(stderr, want) {
		t.Errorf("stderr lacks %q:\n%s", want, stderr)
	}
}

func TestRateLimitMessage(t *testing.T) {
	f := versionsFixture(t)
	f.RateLimit(dataviewRepo)
	s := newSandbox(t, f)
	stderr := lsRemoteFails(t, s, "obsidian:dataview")
	for _, want := range []string{"GitHub API rate limit or access denied for " + dataviewRepo + " (HTTP 403)", "Set GITHUB_TOKEN"} {
		if !strings.Contains(stderr, want) {
			t.Errorf("stderr lacks %q:\n%s", want, stderr)
		}
	}
}

func TestSendsToken(t *testing.T) {
	f := versionsFixture(t)
	s := newSandbox(t, f)
	s.SetEnv("GITHUB_TOKEN", "t0k")
	lsRemote(t, s, "obsidian:dataview")
	if got := f.AuthHeaders(); !slices.Contains(got, "Bearer t0k") {
		t.Fatalf("Authorization headers = %q, want one to be %q", got, "Bearer t0k")
	}
}
