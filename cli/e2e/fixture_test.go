//go:build e2e

package e2e

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"sync"
	"testing"
	"time"
)

// Release is one GitHub release served by the fixture. Files maps asset name
// to its content; each asset is served at <URL>/dl/<repo>/<tag>/<name>.
type Release struct {
	Tag        string
	Prerelease bool
	Draft      bool
	CreatedAt  string // RFC 3339; defaults to a date that increases with each AddRelease
	Files      map[string]string
	BadDigest  bool // advertise a digest that does not match the served bytes
}

// Fixture is a local stand-in for the Obsidian community directory
// (raw.githubusercontent.com) and the GitHub releases API.
type Fixture struct {
	srv *httptest.Server

	mu       sync.Mutex
	plugins  []registryEntry
	removed  []removedEntry
	releases map[string][]Release
	added    int
	limited  map[string]bool
	auth     []string

	registryFetches int // requests for community-plugins.json
}

type registryEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Repo string `json:"repo"`
}

type removedEntry struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
}

type ghAsset struct {
	Name               string `json:"name"`
	BrowserDownloadURL string `json:"browser_download_url"`
	Digest             string `json:"digest"`
}

type ghRelease struct {
	TagName    string    `json:"tag_name"`
	Draft      bool      `json:"draft"`
	Prerelease bool      `json:"prerelease"`
	CreatedAt  string    `json:"created_at"`
	Assets     []ghAsset `json:"assets"`
}

func newFixture(t *testing.T) *Fixture {
	t.Helper()
	f := &Fixture{
		releases: map[string][]Release{},
		limited:  map[string]bool{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /community-plugins.json", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.registryFetches++
		writeJSON(w, append([]registryEntry{}, f.plugins...))
	})
	mux.HandleFunc("GET /community-plugins-removed.json", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		writeJSON(w, append([]removedEntry{}, f.removed...))
	})
	mux.HandleFunc("GET /repos/{owner}/{repo}/releases", f.serveReleases)
	mux.HandleFunc("GET /dl/{owner}/{repo}/{tag}/{name}", f.serveAsset)
	f.srv = httptest.NewServer(mux)
	t.Cleanup(f.srv.Close)
	return f
}

// URL is the base URL for both MISE_OBSIDIAN_REGISTRY_BASE and MISE_OBSIDIAN_GITHUB_API.
func (f *Fixture) URL() string { return f.srv.URL }

// AddPlugin lists id -> repo in community-plugins.json.
func (f *Fixture) AddPlugin(id, repo string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.plugins = append(f.plugins, registryEntry{ID: id, Name: id, Repo: repo})
}

// RemovePlugin lists id in community-plugins-removed.json with reason.
func (f *Fixture) RemovePlugin(id, reason string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.removed = append(f.removed, removedEntry{ID: id, Name: id, Reason: reason})
}

// AddRelease publishes r for repo ("owner/name").
func (f *Fixture) AddRelease(repo string, r Release) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.added++
	if r.CreatedAt == "" {
		base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
		r.CreatedAt = base.AddDate(0, 0, f.added).Format(time.RFC3339)
	}
	f.releases[repo] = append(f.releases[repo], r)
}

// RateLimit makes the releases API answer 403 for repo.
func (f *Fixture) RateLimit(repo string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.limited[repo] = true
}

// AuthHeaders returns the Authorization header of every releases API request
// received so far ("" when none was sent).
func (f *Fixture) AuthHeaders() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string{}, f.auth...)
}

func (f *Fixture) serveReleases(w http.ResponseWriter, r *http.Request) {
	repo := r.PathValue("owner") + "/" + r.PathValue("repo")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.auth = append(f.auth, r.Header.Get("Authorization"))
	if f.limited[repo] {
		w.Header().Set("X-RateLimit-Remaining", "0")
		http.Error(w, `{"message":"API rate limit exceeded"}`, http.StatusForbidden)
		return
	}
	rels, ok := f.releases[repo]
	if !ok {
		http.Error(w, `{"message":"Not Found"}`, http.StatusNotFound)
		return
	}
	// GitHub lists newest first.
	sorted := append([]Release{}, rels...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].CreatedAt > sorted[j].CreatedAt })

	perPage := queryInt(r, "per_page", 30)
	page := queryInt(r, "page", 1)
	start := min((page-1)*perPage, len(sorted))
	end := min(start+perPage, len(sorted))

	out := []ghRelease{}
	for _, rel := range sorted[start:end] {
		gr := ghRelease{TagName: rel.Tag, Draft: rel.Draft, Prerelease: rel.Prerelease, CreatedAt: rel.CreatedAt, Assets: []ghAsset{}}
		names := make([]string, 0, len(rel.Files))
		for name := range rel.Files {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			sum := sha256.Sum256([]byte(rel.Files[name]))
			if rel.BadDigest {
				sum = sha256.Sum256([]byte(rel.Files[name] + "tampered"))
			}
			gr.Assets = append(gr.Assets, ghAsset{
				Name:               name,
				BrowserDownloadURL: fmt.Sprintf("%s/dl/%s/%s/%s", f.srv.URL, repo, rel.Tag, name),
				Digest:             "sha256:" + hex.EncodeToString(sum[:]),
			})
		}
		out = append(out, gr)
	}
	writeJSON(w, out)
}

func (f *Fixture) serveAsset(w http.ResponseWriter, r *http.Request) {
	repo := r.PathValue("owner") + "/" + r.PathValue("repo")
	tag, name := r.PathValue("tag"), r.PathValue("name")
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, rel := range f.releases[repo] {
		if rel.Tag != tag {
			continue
		}
		if content, ok := rel.Files[name]; ok {
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write([]byte(content))
			return
		}
	}
	http.NotFound(w, r)
}

func queryInt(r *http.Request, key string, def int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(key))
	if err != nil || n < 1 {
		return def
	}
	return n
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}
