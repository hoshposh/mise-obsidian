// Package obsidian reloads a vault that is already open in a running Obsidian,
// through Obsidian's own CLI. It never starts Obsidian and never opens a closed
// vault: any `obsidian vault=<name> …` call opens that vault if it is closed,
// so every step before the reload only reads state that cannot have that
// effect.
package obsidian

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

var (
	// ErrUnsupported: the reload is only implemented (and verified) on Linux.
	ErrUnsupported = errors.New("--reload-obsidian is only supported on Linux")
	// ErrNotRunning: Obsidian's CLI socket does not answer.
	ErrNotRunning = errors.New("Obsidian is not running")
	// ErrVaultNotOpen: Obsidian does not have the vault open.
	ErrVaultNotOpen = errors.New("the vault is not open in Obsidian")
)

// reloadExecuted is what Obsidian's CLI prints when the command ran. The CLI
// exits 0 on failure too, so this line is the only success signal.
const reloadExecuted = "Executed: app:reload"

// Client talks to a running Obsidian. Its fields are the seams tests replace.
type Client struct {
	GOOS       string
	SocketPath string
	ConfigPath string
	// Run executes the obsidian binary with args and returns its stdout.
	Run func(ctx context.Context, args ...string) (string, error)
}

// System returns a Client for this machine's Obsidian.
func System() *Client {
	home, _ := os.UserHomeDir()
	return &Client{
		GOOS:       runtime.GOOS,
		SocketPath: DefaultSocketPath(os.Getenv, home),
		ConfigPath: DefaultConfigPath(os.Getenv, home),
		Run:        runObsidian,
	}
}

// DefaultSocketPath is where a running Obsidian listens for its CLI.
func DefaultSocketPath(getenv func(string) string, home string) string {
	if d := getenv("XDG_RUNTIME_DIR"); d != "" {
		return filepath.Join(d, ".obsidian-cli.sock")
	}
	return filepath.Join(home, ".obsidian-cli.sock")
}

// DefaultConfigPath is Obsidian's list of known vaults.
func DefaultConfigPath(getenv func(string) string, home string) string {
	if d := getenv("XDG_CONFIG_HOME"); d != "" {
		return filepath.Join(d, "obsidian", "obsidian.json")
	}
	return filepath.Join(home, ".config", "obsidian", "obsidian.json")
}

// runTimeout bounds one obsidian CLI call.
var runTimeout = 10 * time.Second

func runObsidian(ctx context.Context, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, runTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "obsidian", args...)
	cmd.Dir = os.TempDir()
	// If obsidian leaves a child holding stdout, stop waiting shortly after
	// the timeout rather than hanging the sync.
	cmd.WaitDelay = 2 * time.Second
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		if msg := strings.TrimSpace(errb.String()); msg != "" {
			return out.String(), fmt.Errorf("%w: %s", err, msg)
		}
		return out.String(), err
	}
	return out.String(), nil
}

// Reload reloads the vault at vaultRoot without saving, if Obsidian has it
// open, and returns the vault's name in Obsidian.
func (c *Client) Reload(ctx context.Context, vaultRoot string) (string, error) {
	if c.GOOS != "linux" {
		return "", ErrUnsupported
	}
	if err := c.stillOpen(vaultRoot); err != nil {
		return "", err
	}
	name, err := c.VaultName(ctx, vaultRoot)
	if err != nil {
		return "", err
	}
	// Check again right before the only call that names the vault: it would
	// start Obsidian if it quit, or reopen the vault if it was closed, in the
	// meantime. This narrows that window to one process start; it cannot
	// close it entirely.
	if err := c.stillOpen(vaultRoot); err != nil {
		return "", err
	}
	out, err := c.Run(ctx, "vault="+name, "command", "id=app:reload")
	if err != nil {
		return "", fmt.Errorf("obsidian command id=app:reload: %w", err)
	}
	for _, line := range strings.Split(out, "\n") {
		if strings.TrimSpace(line) == reloadExecuted {
			return name, nil
		}
	}
	return "", fmt.Errorf("obsidian command id=app:reload: %s", strings.TrimSpace(out))
}

// stillOpen checks that Obsidian answers on its socket and has the vault open.
func (c *Client) stillOpen(vaultRoot string) error {
	conn, err := net.DialTimeout("unix", c.SocketPath, time.Second)
	if err != nil {
		return ErrNotRunning
	}
	conn.Close()
	open, err := c.VaultOpen(vaultRoot)
	if err != nil {
		return err
	}
	if !open {
		return ErrVaultNotOpen
	}
	return nil
}

// VaultOpen reports whether obsidian.json marks the vault at vaultRoot as
// open. A missing, unreadable or malformed file means "not open".
func (c *Client) VaultOpen(vaultRoot string) (bool, error) {
	data, err := os.ReadFile(c.ConfigPath)
	if err != nil {
		return false, nil
	}
	var cfg struct {
		Vaults map[string]struct {
			Path string `json:"path"`
			Open bool   `json:"open"`
		} `json:"vaults"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return false, nil
	}
	root := canonical(vaultRoot)
	for _, v := range cfg.Vaults {
		if v.Open && canonical(v.Path) == root {
			return true, nil
		}
	}
	return false, nil
}

// VaultName finds the name Obsidian's CLI uses for the vault at vaultRoot. It
// refuses a name another known vault shares, since `vault=<name>` could then
// reach the wrong vault.
func (c *Client) VaultName(ctx context.Context, vaultRoot string) (string, error) {
	out, err := c.Run(ctx, "vaults", "verbose")
	if err != nil {
		return "", fmt.Errorf("obsidian vaults verbose: %w", err)
	}
	root := canonical(vaultRoot)
	type vault struct{ name, path string }
	var vaults []vault
	for _, line := range strings.Split(out, "\n") {
		name, path, ok := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		if ok {
			vaults = append(vaults, vault{name, path})
		}
	}
	name := ""
	for _, v := range vaults {
		if canonical(v.path) != root {
			continue
		}
		if name != "" {
			return "", fmt.Errorf("Obsidian lists the vault at %s more than once (%q and %q); not reloading", vaultRoot, name, v.name)
		}
		name = v.name
	}
	if name == "" {
		return "", fmt.Errorf("Obsidian does not list a vault at %s", vaultRoot)
	}
	for _, v := range vaults {
		if v.name == name && canonical(v.path) != root {
			return "", fmt.Errorf("Obsidian knows two vaults with the same name %q (%s); not reloading", name, v.path)
		}
	}
	return name, nil
}

// canonical resolves symlinks and cleans a path, falling back to the cleaned
// absolute path when it cannot be resolved.
func canonical(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	if a, err := filepath.Abs(p); err == nil {
		return filepath.Clean(a)
	}
	return filepath.Clean(p)
}
