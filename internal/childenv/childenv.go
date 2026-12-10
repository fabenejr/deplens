// Package childenv builds the environment of the programs deplens runs.
package childenv

import (
	"os"
	"slices"
	"strings"
)

// secrets are the AI provider keys: package managers, git hooks and scanners
// run code from the project or its dependencies and never need them.
var secrets = []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "GOOGLE_API_KEY", "OPENROUTER_API_KEY", "DEPLENS_AI_API_KEY"}

// NoCurrentDirSearch stops cmd.exe on Windows from looking for a program
// named without a path in the current directory, which may be an untrusted
// project. npm's .cmd shims call a bare "node".
const NoCurrentDirSearch = "NoDefaultCurrentDirectoryInExePath=1"

// Environ is the user's environment without the AI keys, plus extra.
func Environ(extra ...string) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		// Windows ignores the case of variable names.
		return slices.ContainsFunc(secrets, func(s string) bool { return strings.EqualFold(s, name) })
	})
	return append(env, extra...)
}
