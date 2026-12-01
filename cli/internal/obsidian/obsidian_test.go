package obsidian

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"
)

// recorder stands in for the obsidian binary: it records every call and
// answers from canned output keyed by the first argument.
type recorder struct {
	calls  [][]string
	vaults string // output of `vaults verbose`
	reload string // output of the reload call
	err    error  // returned by the reload call
}

func (r *recorder) run(_ context.Context, args ...string) (string, error) {
	r.calls = append(r.calls, args)
	if len(args) > 0 && args[0] == "vaults" {
		return r.vaults, nil
	}
	if r.err != nil {
		return "", r.err
	}
	return r.reload, nil
}

func (r *recorder) targetedVault() bool {
	for _, c := range r.calls {
		for _, a := range c {
			if strings.HasPrefix(a, "vault=") {
				return true
			}
		}
	}
	return false
}

// listen starts a Unix socket in a temp dir, as a running Obsidian would.
func listen(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "s.sock")
	l, err := net.Listen("unix", p)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	return p
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "obsidian.json")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func openConfig(t *testing.T, root string) string {
	return writeConfig(t, `{"cli":true,"vaults":{"a":{"path":`+q(root)+`,"ts":1,"open":true},"b":{"path":"/elsewhere","ts":2}}}`)
}

// q JSON-quotes s, so paths with backslashes (Windows) stay valid JSON.
func q(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func newVaultDir(t *testing.T, name string) string {
	t.Helper()
	d := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(d, 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := filepath.EvalSymlinks(d)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func client(sock, cfg string, r *recorder) *Client {
	return &Client{GOOS: "linux", SocketPath: sock, ConfigPath: cfg, Run: r.run}
}

func TestDefaultPaths(t *testing.T) {
	env := map[string]string{}
	get := func(k string) string { return env[k] }
	if got := DefaultSocketPath(get, "/home/u"); got != filepath.Join("/home/u", ".obsidian-cli.sock") {
		t.Errorf("socket without XDG_RUNTIME_DIR = %q", got)
	}
	if got := DefaultConfigPath(get, "/home/u"); got != filepath.Join("/home/u", ".config", "obsidian", "obsidian.json") {
		t.Errorf("config without XDG_CONFIG_HOME = %q", got)
	}
	env["XDG_RUNTIME_DIR"] = "/run/u"
	env["XDG_CONFIG_HOME"] = "/c"
	if got := DefaultSocketPath(get, "/home/u"); got != filepath.Join("/run/u", ".obsidian-cli.sock") {
		t.Errorf("socket with XDG_RUNTIME_DIR = %q", got)
	}
	if got := DefaultConfigPath(get, "/home/u"); got != filepath.Join("/c", "obsidian", "obsidian.json") {
		t.Errorf("config with XDG_CONFIG_HOME = %q", got)
	}
}

func TestReloadUnsupportedOS(t *testing.T) {
	r := &recorder{}
	c := client(listen(t), openConfig(t, "/v"), r)
	c.GOOS = "darwin"
	_, err := c.Reload(context.Background(), "/v")
	if !errors.Is(err, ErrUnsupported) {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("calls = %v, want none", r.calls)
	}
}

func TestReloadNotRunning(t *testing.T) {
	r := &recorder{}
	root := newVaultDir(t, "v")
	c := client(filepath.Join(t.TempDir(), "missing.sock"), openConfig(t, root), r)
	_, err := c.Reload(context.Background(), root)
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("err = %v, want ErrNotRunning", err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("calls = %v, want none", r.calls)
	}
}

func TestReloadStaleSocketFile(t *testing.T) {
	r := &recorder{}
	root := newVaultDir(t, "v")
	stale := filepath.Join(t.TempDir(), "s.sock")
	if err := os.WriteFile(stale, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := client(stale, openConfig(t, root), r).Reload(context.Background(), root)
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("err = %v, want ErrNotRunning", err)
	}
	if len(r.calls) != 0 {
		t.Fatalf("calls = %v, want none", r.calls)
	}
}

func TestReloadVaultNotOpen(t *testing.T) {
	root := newVaultDir(t, "v")
	for name, cfg := range map[string]string{
		"open absent": `{"vaults":{"a":{"path":` + q(root) + `,"ts":1}}}`,
		"open false":  `{"vaults":{"a":{"path":` + q(root) + `,"ts":1,"open":false}}}`,
		"other vault": `{"vaults":{"a":{"path":"/elsewhere","ts":1,"open":true}}}`,
	} {
		t.Run(name, func(t *testing.T) {
			r := &recorder{vaults: "v\t" + root + "\n"}
			_, err := client(listen(t), writeConfig(t, cfg), r).Reload(context.Background(), root)
			if !errors.Is(err, ErrVaultNotOpen) {
				t.Fatalf("err = %v, want ErrVaultNotOpen", err)
			}
			if r.targetedVault() {
				t.Fatalf("a vault= call was made: %v", r.calls)
			}
		})
	}
}

func TestVaultOpenBadConfig(t *testing.T) {
	root := newVaultDir(t, "v")
	for name, path := range map[string]string{
		"missing":   filepath.Join(t.TempDir(), "nope.json"),
		"malformed": writeConfig(t, "{"),
		"no vaults": writeConfig(t, `{"cli":true}`),
	} {
		t.Run(name, func(t *testing.T) {
			open, err := (&Client{ConfigPath: path}).VaultOpen(root)
			if err != nil || open {
				t.Fatalf("VaultOpen = %v, %v; want false, nil", open, err)
			}
		})
	}
}

func TestVaultOpenPathSpellings(t *testing.T) {
	root := newVaultDir(t, "v")
	if open, err := (&Client{ConfigPath: openConfig(t, root+"/")}).VaultOpen(root); err != nil || !open {
		t.Errorf("trailing slash in config: VaultOpen = %v, %v", open, err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if open, err := (&Client{ConfigPath: openConfig(t, root)}).VaultOpen(link); err != nil || !open {
		t.Errorf("vault reached through a symlink: VaultOpen = %v, %v", open, err)
	}
	if open, err := (&Client{ConfigPath: openConfig(t, link)}).VaultOpen(root); err != nil || !open {
		t.Errorf("config path is a symlink: VaultOpen = %v, %v", open, err)
	}
}

func TestReloadHappyPath(t *testing.T) {
	root := newVaultDir(t, "My Vault")
	r := &recorder{vaults: "My Vault\t" + root + "\nother\t/o\n", reload: "Executed: app:reload\n"}
	name, err := client(listen(t), openConfig(t, root), r).Reload(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	if name != "My Vault" {
		t.Errorf("name = %q", name)
	}
	want := []string{"vault=My Vault", "command", "id=app:reload"}
	if last := r.calls[len(r.calls)-1]; !reflect.DeepEqual(last, want) {
		t.Errorf("reload call = %q, want %q", last, want)
	}
}

func TestVaultNameNoMatch(t *testing.T) {
	root := newVaultDir(t, "v")
	r := &recorder{vaults: "other\t/o\n"}
	_, err := (&Client{Run: r.run}).VaultName(context.Background(), root)
	if err == nil || !strings.Contains(err.Error(), root) {
		t.Fatalf("err = %v, want it to mention %s", err, root)
	}
}

func TestVaultNameDuplicate(t *testing.T) {
	root := newVaultDir(t, "v")
	r := &recorder{vaults: "v\t" + root + "\nv\t/elsewhere\n"}
	_, err := (&Client{Run: r.run}).VaultName(context.Background(), root)
	if err == nil || !strings.Contains(err.Error(), `"v"`) || !strings.Contains(err.Error(), "same name") {
		t.Fatalf("err = %v, want a same-name error naming \"v\"", err)
	}
}

func TestReloadRunFailure(t *testing.T) {
	root := newVaultDir(t, "v")
	boom := errors.New(`exec: "obsidian": executable file not found in $PATH`)
	r := &recorder{vaults: "v\t" + root + "\n", err: boom}
	_, err := client(listen(t), openConfig(t, root), r).Reload(context.Background(), root)
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want it to wrap %v", err, boom)
	}
}

// Obsidian's CLI exits 0 even on failure; only "Executed: app:reload" means
// the reload ran (verified in the design's Task 1 section).
func TestReloadOutputWithoutExecuted(t *testing.T) {
	root := newVaultDir(t, "v")
	r := &recorder{vaults: "v\t" + root + "\n", reload: `Error: Command "app:reload" not found.` + "\n"}
	_, err := client(listen(t), openConfig(t, root), r).Reload(context.Background(), root)
	if err == nil || !strings.Contains(err.Error(), `Error: Command "app:reload" not found.`) {
		t.Fatalf("err = %v, want the CLI's error output", err)
	}
}

// beforeVaults runs a hook when the recorder answers `vaults verbose`, to
// change the world between the first checks and the reload.
type hookedRecorder struct {
	recorder
	onVaults func()
}

func (h *hookedRecorder) run(ctx context.Context, args ...string) (string, error) {
	if len(args) > 0 && args[0] == "vaults" && h.onVaults != nil {
		h.onVaults()
	}
	return h.recorder.run(ctx, args...)
}

func TestReloadVaultClosedDuringLookup(t *testing.T) {
	root := newVaultDir(t, "v")
	cfg := openConfig(t, root)
	h := &hookedRecorder{recorder: recorder{vaults: "v\t" + root + "\n", reload: "Executed: app:reload\n"}}
	h.onVaults = func() { // the person closes the vault while we look its name up
		if err := os.WriteFile(cfg, []byte(`{"vaults":{"a":{"path":`+q(root)+`,"ts":1}}}`), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := &Client{GOOS: "linux", SocketPath: listen(t), ConfigPath: cfg, Run: h.run}
	_, err := c.Reload(context.Background(), root)
	if !errors.Is(err, ErrVaultNotOpen) {
		t.Fatalf("err = %v, want ErrVaultNotOpen", err)
	}
	if h.targetedVault() {
		t.Fatalf("a vault= call was made: %v", h.calls)
	}
}

func TestReloadObsidianQuitDuringLookup(t *testing.T) {
	root := newVaultDir(t, "v")
	sock := filepath.Join(t.TempDir(), "s.sock")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Skipf("unix sockets unavailable: %v", err)
	}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	h := &hookedRecorder{recorder: recorder{vaults: "v\t" + root + "\n", reload: "Executed: app:reload\n"}}
	h.onVaults = func() { l.Close() } // Obsidian quits while we look the name up
	c := &Client{GOOS: "linux", SocketPath: sock, ConfigPath: openConfig(t, root), Run: h.run}
	_, err = c.Reload(context.Background(), root)
	if !errors.Is(err, ErrNotRunning) {
		t.Fatalf("err = %v, want ErrNotRunning", err)
	}
	if h.targetedVault() {
		t.Fatalf("a vault= call was made: %v", h.calls)
	}
}

func TestVaultNameSamePathTwice(t *testing.T) {
	root := newVaultDir(t, "v")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	r := &recorder{vaults: "v\t" + root + "\nv-link\t" + link + "\n"}
	_, err := (&Client{Run: r.run}).VaultName(context.Background(), root)
	if err == nil || !strings.Contains(err.Error(), "more than once") {
		t.Fatalf("err = %v, want a listed-more-than-once error", err)
	}
}

// An obsidian that leaves a grandchild holding stdout must not hang the sync.
func TestRunObsidianDoesNotHangOnGrandchild(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("shell script fake")
	}
	bin := t.TempDir()
	script := "#!/bin/sh\n(sleep 30) &\nsleep 30\n"
	if err := os.WriteFile(filepath.Join(bin, "obsidian"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	defer func(old time.Duration) { runTimeout = old }(runTimeout)
	runTimeout = 200 * time.Millisecond
	start := time.Now()
	_, err := runObsidian(context.Background(), "vaults", "verbose")
	if err == nil {
		t.Fatal("want a timeout error")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("runObsidian took %v; a grandchild holding stdout must not block it", d)
	}
}
