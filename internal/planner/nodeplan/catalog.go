package nodeplan

import (
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

// workspaceYAML is pnpm-workspace.yaml kept as text. deplens edits only the
// default catalog ("catalog:"), line by line, so comments and the rest of the
// file stay untouched.
type workspaceYAML struct {
	src string
}

// catalog returns the default catalog entries.
func (w *workspaceYAML) catalog() map[string]string {
	var doc struct {
		Catalog  map[string]string            `yaml:"catalog"`
		Catalogs map[string]map[string]string `yaml:"catalogs"`
	}
	_ = yaml.Unmarshal([]byte(w.src), &doc) // unreadable file: no catalog
	out := map[string]string{}
	for k, v := range doc.Catalogs["default"] {
		out[k] = v
	}
	for k, v := range doc.Catalog {
		out[k] = v
	}
	return out
}

var catalogHeader = regexp.MustCompile(`^catalog:\s*(#.*)?$`)

// setCatalog sets name to spec in the default catalog, adding the entry (and
// the catalog) when missing.
func (w *workspaceYAML) setCatalog(name, spec string) {
	nl := "\n"
	if strings.Contains(w.src, "\r\n") {
		nl = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(w.src, "\r\n", "\n"), "\n")
	entry := func(indent string) string { return indent + yamlKey(name) + ": " + yamlValue(spec) }

	header := -1
	for i, l := range lines {
		if catalogHeader.MatchString(l) {
			header = i
			break
		}
	}
	if header < 0 {
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		lines = append(lines, "", "catalog:", entry("  "), "")
		w.src = strings.Join(lines, nl)
		return
	}

	// Entries are the indented (or blank/comment) lines after the header.
	end := header + 1
	var keys []string
	var keyLine []int
	indent := "  "
	for end < len(lines) {
		l := lines[end]
		trimmed := strings.TrimLeft(l, " \t")
		if l != "" && trimmed == l {
			break // next top-level key
		}
		if trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			indent = l[:len(l)-len(trimmed)]
			key, _, _ := strings.Cut(trimmed, ":")
			key = strings.Trim(key, `'"`)
			if key == name {
				lines[end] = entry(indent)
				w.src = strings.Join(lines, nl)
				return
			}
			keys = append(keys, key)
			keyLine = append(keyLine, end)
		}
		end++
	}
	at := header + 1
	if len(keys) > 0 {
		at = keyLine[len(keyLine)-1] + 1
		if sort.StringsAreSorted(keys) {
			if i := sort.SearchStrings(keys, name); i < len(keys) {
				at = keyLine[i]
			}
		}
	}
	lines = append(lines[:at], append([]string{entry(indent)}, lines[at:]...)...)
	w.src = strings.Join(lines, nl)
}

// yamlKey quotes keys YAML would misread ("@scope/pkg" starts with a reserved
// indicator).
func yamlKey(s string) string {
	if needsQuotes(s) {
		return singleQuote(s)
	}
	return s
}

func yamlValue(s string) string {
	if needsQuotes(s) {
		return singleQuote(s)
	}
	return s
}

func needsQuotes(s string) bool {
	if s == "" || strings.TrimSpace(s) != s {
		return true
	}
	if strings.ContainsAny(s[:1], "@`!&*|>'\"%#,[]{}?:-") {
		return true
	}
	return strings.Contains(s, ": ") || strings.Contains(s, " #")
}

func singleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}
