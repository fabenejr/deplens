package javascript

import "strings"

// PackageName returns the npm package name addressed by a module specifier.
//
//	"lodash/merge"        -> "lodash", true
//	"@scope/pkg/sub/path" -> "@scope/pkg", true
//	"./local", "/abs"     -> "", false
//	"node:fs", "fs"       -> "", false (Node.js built-ins)
//	"https://..."         -> "", false
//	"~/x", "$lib/x"       -> "", false (bundler aliases)
func PackageName(spec string) (string, bool) {
	if spec == "" || strings.HasPrefix(spec, ".") || strings.HasPrefix(spec, "/") ||
		strings.HasPrefix(spec, "#") || strings.Contains(spec, ":") || strings.HasPrefix(spec, `\`) {
		return "", false
	}
	parts := strings.SplitN(spec, "/", 3)
	name := parts[0]
	if strings.HasPrefix(name, "@") {
		if len(parts) < 2 || parts[1] == "" || name == "@" {
			return "", false
		}
		name = parts[0] + "/" + parts[1]
	} else if builtins[name] {
		return "", false
	}
	if !validName(name) {
		return "", false // bundler aliases such as "~/x" or "$lib/x"
	}
	return name, true
}

// validName checks the parts of an npm name start like npm requires: with a
// letter or digit (scope included). It is deliberately loose otherwise, to
// accept legacy names with uppercase letters.
func validName(name string) bool {
	for _, part := range strings.SplitN(strings.TrimPrefix(name, "@"), "/", 2) {
		if part == "" {
			return false
		}
		if !isAlnum(part[0]) {
			return false
		}
	}
	return true
}

// builtins lists Node.js core modules importable without the "node:" prefix.
var builtins = map[string]bool{
	"assert": true, "async_hooks": true, "buffer": true, "child_process": true,
	"cluster": true, "console": true, "constants": true, "crypto": true,
	"dgram": true, "diagnostics_channel": true, "dns": true, "domain": true,
	"events": true, "fs": true, "http": true, "http2": true, "https": true,
	"inspector": true, "module": true, "net": true, "os": true, "path": true,
	"perf_hooks": true, "process": true, "punycode": true, "querystring": true,
	"readline": true, "repl": true, "stream": true, "string_decoder": true,
	"sys": true, "timers": true, "tls": true, "trace_events": true, "tty": true,
	"url": true, "util": true, "v8": true, "vm": true, "wasi": true,
	"worker_threads": true, "zlib": true,
}

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}
