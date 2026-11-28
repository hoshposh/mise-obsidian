// Command obsidian-mise syncs Obsidian plugins installed by mise into a vault.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/hoshposh/mise-obsidian/cli/internal/mise"
	"github.com/hoshposh/mise-obsidian/cli/internal/vaultsync"
)

// version is set at build time with -ldflags "-X main.version=...".
var version = "dev"

const usage = `usage: obsidian-mise <command> [flags]

commands:
  sync    copy plugins installed by mise into the vault

  obsidian-mise sync [--vault PATH] [--dry-run] [--allow-no-lock] [--backend NAME]
  obsidian-mise --version
`

const reloadLine = "Reload Obsidian to pick up plugin changes."

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, mise.ExecRunner{}))
}

// run executes the CLI and returns the process exit code.
func run(args []string, stdout, stderr io.Writer, m mise.Runner) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch args[0] {
	case "--version":
		fmt.Fprintf(stdout, "obsidian-mise %s\n", version)
		return 0
	case "sync":
		return runSync(args[1:], stdout, stderr, m)
	default:
		fmt.Fprintf(stderr, "obsidian-mise: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

func runSync(args []string, stdout, stderr io.Writer, m mise.Runner) int {
	fs := flag.NewFlagSet("sync", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, usage) }
	var opts vaultsync.Options
	fs.StringVar(&opts.Vault, "vault", "", "path to the Obsidian vault (default: current directory)")
	fs.StringVar(&opts.Backend, "backend", "obsidian", "mise backend name")
	fs.BoolVar(&opts.DryRun, "dry-run", false, "report what would change without writing")
	fs.BoolVar(&opts.AllowNoLock, "allow-no-lock", false, "do not require mise.lock")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(stderr, "obsidian-mise sync: unexpected argument %q\n\n%s", fs.Arg(0), usage)
		return 2
	}
	// mise sets MISE_INSTALLED_TOOLS for postinstall hooks.
	hookMode := false
	if env, ok := os.LookupEnv("MISE_INSTALLED_TOOLS"); ok {
		installed, err := mise.ParseInstalledTools(env)
		if err != nil {
			fmt.Fprintln(stderr, "! ignoring malformed MISE_INSTALLED_TOOLS")
		} else {
			opts.InstalledTools = installed
			hookMode = true
		}
	}
	if opts.Vault == "" && hookMode {
		// mise does not quote {{config_root}} in hook commands, so a vault path
		// with spaces cannot be passed as an argument; mise exports it instead.
		opts.Vault = os.Getenv("MISE_CONFIG_ROOT")
	}
	if opts.Vault == "" {
		cwd, err := os.Getwd()
		if err != nil {
			fmt.Fprintf(stderr, "error: %v\n", err)
			return 1
		}
		opts.Vault = cwd
	}

	res, err := vaultsync.Run(context.Background(), m, opts)
	// Print whatever happened before reporting a fatal error: files may have
	// been copied even when saving the vault's records failed.
	for _, l := range res.Lines {
		fmt.Fprintln(stdout, l)
	}
	for _, w := range res.Warnings {
		fmt.Fprintln(stderr, w)
	}
	if err != nil {
		fmt.Fprintf(stderr, "error: %v\n", err)
		return 1
	}
	if res.Changed && !opts.DryRun {
		fmt.Fprintln(stdout, reloadLine)
	}
	if res.Failed {
		return 1
	}
	return 0
}
