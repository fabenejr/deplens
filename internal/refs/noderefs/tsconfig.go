package noderefs

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// aliases tells which bare-looking specifiers of one workspace are its own
// code, according to its tsconfig/jsconfig files ("paths" and "baseUrl").
type aliases struct {
	exact    map[string]bool
	prefixes []string // from "@/*" style keys, without the "*"
	// baseDirs are absolute baseUrl folders: "components/Button" is internal
	// when <baseDir>/components exists.
	baseDirs []string
}

// maxExtendsDepth bounds "extends" chains (and cycles).
const maxExtendsDepth = 10

// loadAliases reads every tsconfig*.json and jsconfig*.json at the top of a
// workspace folder (Vite projects keep paths in tsconfig.app.json) and the
// configs they extend. Errors are ignored: aliases are a best-effort hint.
func loadAliases(root, wsDir string) *aliases {
	a := &aliases{exact: map[string]bool{}}
	entries, err := os.ReadDir(wsDir)
	if err != nil {
		return a
	}
	for _, e := range entries {
		n := e.Name()
		if e.Type().IsRegular() && strings.HasSuffix(n, ".json") &&
			(strings.HasPrefix(n, "tsconfig") || strings.HasPrefix(n, "jsconfig")) {
			a.addConfig(root, filepath.Join(wsDir, n), 0)
		}
	}
	return a
}

type tsconfig struct {
	Extends         json.RawMessage `json:"extends"`
	CompilerOptions struct {
		BaseURL *string             `json:"baseUrl"`
		Paths   map[string][]string `json:"paths"`
	} `json:"compilerOptions"`
}

func (a *aliases) addConfig(root, file string, depth int) {
	if depth > maxExtendsDepth {
		return
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var cfg tsconfig
	if json.Unmarshal(stripJSONC(data), &cfg) != nil {
		return
	}
	dir := filepath.Dir(file)
	for key := range cfg.CompilerOptions.Paths {
		switch {
		case key == "*":
			// Equivalent to a baseUrl; covered by the targets' existence check below.
			for _, t := range cfg.CompilerOptions.Paths[key] {
				if base, ok := strings.CutSuffix(t, "*"); ok {
					a.baseDirs = append(a.baseDirs, filepath.Join(dir, base))
				}
			}
		case strings.HasSuffix(key, "*"):
			a.prefixes = append(a.prefixes, strings.TrimSuffix(key, "*"))
		default:
			a.exact[key] = true
		}
	}
	if cfg.CompilerOptions.BaseURL != nil {
		a.baseDirs = append(a.baseDirs, filepath.Join(dir, *cfg.CompilerOptions.BaseURL))
	}
	for _, ext := range extendsList(cfg.Extends) {
		if p := resolveExtends(root, dir, ext); p != "" {
			a.addConfig(root, p, depth+1)
		}
	}
}

// extendsList accepts "extends": "x" and (TypeScript 5) "extends": ["x", "y"].
func extendsList(raw json.RawMessage) []string {
	var one string
	if json.Unmarshal(raw, &one) == nil && one != "" {
		return []string{one}
	}
	var many []string
	_ = json.Unmarshal(raw, &many)
	return many
}

// resolveExtends finds the file an "extends" points to: a relative path, or a
// package in node_modules (the config's folder, then the repository root).
func resolveExtends(root, dir, ext string) string {
	var candidates []string
	if strings.HasPrefix(ext, ".") || filepath.IsAbs(ext) {
		p := ext
		if !filepath.IsAbs(p) {
			p = filepath.Join(dir, ext)
		}
		candidates = []string{p, p + ".json"}
	} else {
		for _, nm := range []string{filepath.Join(dir, "node_modules"), filepath.Join(root, "node_modules")} {
			p := filepath.Join(nm, filepath.FromSlash(ext))
			candidates = append(candidates, p, p+".json", filepath.Join(p, "tsconfig.json"))
		}
	}
	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && info.Mode().IsRegular() {
			return c
		}
	}
	return ""
}

// internal reports whether specifier addresses the workspace's own code.
func (a *aliases) internal(spec string) bool {
	if a.exact[spec] {
		return true
	}
	for _, p := range a.prefixes {
		if strings.HasPrefix(spec, p) {
			return true
		}
	}
	if len(a.baseDirs) > 0 {
		first, _, _ := strings.Cut(spec, "/")
		for _, d := range a.baseDirs {
			if existsModule(filepath.Join(d, first)) {
				return true
			}
		}
	}
	return false
}

var moduleExts = []string{"", ".ts", ".tsx", ".js", ".jsx", ".mts", ".mjs", ".cts", ".cjs", ".d.ts"}

func existsModule(p string) bool {
	for _, ext := range moduleExts {
		if _, err := os.Stat(p + ext); err == nil {
			return true
		}
	}
	return false
}

// stripJSONC removes // and /* */ comments and trailing commas, which
// tsconfig files allow, so encoding/json can read them.
func stripJSONC(src []byte) []byte {
	out := make([]byte, 0, len(src))
	inString := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inString {
			out = append(out, c)
			if c == '\\' && i+1 < len(src) {
				i++
				out = append(out, src[i])
			} else if c == '"' {
				inString = false
			}
			continue
		}
		switch {
		case c == '"':
			inString = true
			out = append(out, c)
		case c == '/' && i+1 < len(src) && src[i+1] == '/':
			for i < len(src) && src[i] != '\n' {
				i++
			}
			if i < len(src) {
				out = append(out, '\n')
			}
		case c == '/' && i+1 < len(src) && src[i+1] == '*':
			i += 2
			for i+1 < len(src) && (src[i] != '*' || src[i+1] != '/') {
				i++
			}
			i++
		default:
			out = append(out, c)
		}
	}
	return dropTrailingCommas(out)
}

func dropTrailingCommas(src []byte) []byte {
	out := make([]byte, 0, len(src))
	inString := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		if inString {
			out = append(out, c)
			if c == '\\' && i+1 < len(src) {
				i++
				out = append(out, src[i])
			} else if c == '"' {
				inString = false
			}
			continue
		}
		if c == '"' {
			inString = true
		}
		if c == ',' {
			j := i + 1
			for j < len(src) && (src[j] == ' ' || src[j] == '\t' || src[j] == '\n' || src[j] == '\r') {
				j++
			}
			if j < len(src) && (src[j] == '}' || src[j] == ']') {
				continue
			}
		}
		out = append(out, c)
	}
	return out
}
