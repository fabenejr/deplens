// Package cli wires deplens subcommands. It holds no business logic: each
// command parses flags, calls an internal package and renders the result.
package cli

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
)

// Version is the release being built. A release build may override it with
// -ldflags "-X .../internal/cli.Version=...".
var Version = "0.3.0"

const usageFormat = `deplens — see, explain and manage your project's dependencies

Supports: %s

Usage:
  deplens [command] [flags]       (no command: same as 'deplens ui')

Commands:
  ui                   open the web UI (dashboard and focus mode) in the browser
  why <pkg>[@version]  show every chain that pulls a package into the tree
  drift                packages used by several workspaces at different versions
  dupes                packages installed at several versions or peer variants
  peers                peer dependencies that are missing or out of range
  refs <pkg>[@version] every file and line that imports a package, and which symbols
  undeclared           imports of packages the workspace does not declare
  vulns                installed versions with known vulnerabilities (OSV.dev, or Snyk
                       with -vuln-source snyk); only names and versions are sent
  plan <op> <pkg> ...  simulate update, remove, replace, align or catalog and show the impact
                       (-apply commits it on a new git branch; see 'deplens plan -h')
  explain <pkg> [from] <to>
                       what changes between two versions: changelog, type declarations
                       filtered to what your code imports, and an AI summary with your key
  auth <command>       choose the AI provider and save its key (login, status, test, ...)
  mcp                  MCP server: let your AI assistant use deplens with its own sign-in
  scan [dir]           raw imports of every source file (no lockfile needed)
  version              print the version

Common flags:
  -dir string      repository root containing the lockfile (default ".")
  -ecosystem id    %s; detected from the lockfile when empty
  -json            machine-readable output
  -check           exit with status 1 when problems are found (drift, dupes, peers, undeclared, vulns)

Run 'deplens <command> -h' for all flags of a command.
`

// usage is the help text, naming the supported ecosystems.
func usage() string {
	supports := make([]string, len(ecosystems))
	for i, e := range ecosystems {
		supports[i] = e.Info().Description
	}
	return fmt.Sprintf(usageFormat, strings.Join(supports, ", "), ecosystemIDs())
}

// exit codes
const (
	exitOK       = 0
	exitProblems = 1 // -check found problems, or a runtime error
	exitUsage    = 2
)

// globalFlags are handled by Run itself rather than by a command.
var globalFlags = map[string]bool{"-h": true, "--help": true, "-v": true, "--version": true}

// Run executes the CLI and returns the process exit code.
func Run(args []string, stdout, stderr io.Writer) int {
	// No command, or flags only ("deplens -dir x"): open the UI.
	if len(args) == 0 || (strings.HasPrefix(args[0], "-") && !globalFlags[args[0]]) {
		return runUI(args, stdout, stderr)
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "version", "--version", "-v":
		fmt.Fprintln(stdout, Version)
		return exitOK
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage())
		return exitOK
	case "ui":
		return runUI(rest, stdout, stderr)
	case "scan":
		return runScan(rest, stdout, stderr)
	case "why":
		return runWhy(rest, stdout, stderr)
	case "drift":
		return runDrift(rest, stdout, stderr)
	case "dupes":
		return runDupes(rest, stdout, stderr)
	case "peers":
		return runPeers(rest, stdout, stderr)
	case "refs":
		return runRefs(rest, stdout, stderr)
	case "undeclared":
		return runUndeclared(rest, stdout, stderr)
	case "vulns":
		return runVulns(rest, stdout, stderr)
	case "plan":
		return runPlan(rest, stdout, stderr)
	case "explain":
		return runExplain(rest, stdout, stderr)
	case "mcp":
		return runMCP(rest, stderr)
	case "auth":
		return runAuth(rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "deplens: unknown command %q\n\n%s", cmd, usage())
		return exitUsage
	}
}

// parseFlags parses fs, allowing flags before or after positional arguments
// ("why react -json" and "why -json react"), and maps -h and parse errors to
// an exit code. Positionals are available through fs.Args().
func parseFlags(fs *flag.FlagSet, args []string) (code int, ok bool) {
	var positional []string
	for {
		if err := fs.Parse(args); err != nil {
			if errors.Is(err, flag.ErrHelp) {
				return exitOK, false
			}
			return exitUsage, false
		}
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		if rest[0] == "--" {
			positional = append(positional, rest[1:]...)
			break
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
	// Re-parse with only positionals left so fs.Args() returns them.
	_ = fs.Parse(append([]string{"--"}, positional...))
	return 0, true
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}
