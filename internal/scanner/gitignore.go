package scanner

import (
	"bufio"
	"bytes"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
)

// ignoreRules holds the patterns of one .gitignore file.
//
// deplens implements the matching itself instead of running `git ls-files`:
// running git inside an untrusted repository can execute commands from its
// config (core.fsmonitor), and the walk must also work outside git.
type ignoreRules struct {
	// dir is the folder of the .gitignore, relative to the scan root ("" for the root).
	dir   string
	rules []ignoreRule
}

type ignoreRule struct {
	re       *regexp.Regexp
	negate   bool
	dirOnly  bool
	anchored bool // matched against the path from dir, not only the base name
}

// parseIgnore reads gitignore patterns. Unsupported or invalid lines are skipped.
func parseIgnore(dir string, data []byte) *ignoreRules {
	r := &ignoreRules{dir: dir}
	sc := bufio.NewScanner(bytes.NewReader(data))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), " \t\r")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		var rule ignoreRule
		if strings.HasPrefix(line, "!") {
			rule.negate = true
			line = line[1:]
		} else if strings.HasPrefix(line, `\!`) || strings.HasPrefix(line, `\#`) {
			line = line[1:]
		}
		if strings.HasSuffix(line, "/") {
			rule.dirOnly = true
			line = strings.TrimRight(line, "/")
		}
		if line == "" {
			continue
		}
		if strings.Contains(line, "/") {
			rule.anchored = true
			line = strings.TrimPrefix(line, "/")
		}
		re, err := regexp.Compile("^" + globToRegexp(line) + "$")
		if err != nil {
			continue
		}
		rule.re = re
		r.rules = append(r.rules, rule)
	}
	return r
}

// globToRegexp translates a gitignore glob: "*" and "?" stay inside one path
// segment, "**" crosses segments, and [...] is a character class.
func globToRegexp(glob string) string {
	var b strings.Builder
	for i := 0; i < len(glob); i++ {
		c := glob[i]
		switch c {
		case '*':
			if i+1 < len(glob) && glob[i+1] == '*' {
				i++
				if i+1 < len(glob) && glob[i+1] == '/' {
					i++
					b.WriteString("(?:.*/)?") // "**/" matches zero or more folders
				} else {
					b.WriteString(".*")
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			end := strings.IndexByte(glob[i+1:], ']')
			if end < 0 {
				b.WriteString(`\[`)
				continue
			}
			class := glob[i+1 : i+1+end]
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			b.WriteString("[" + strings.ReplaceAll(class, `\`, `\\`) + "]")
			i += end + 1
		case '\\':
			if i+1 < len(glob) {
				i++
				b.WriteString(regexp.QuoteMeta(string(glob[i])))
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	return b.String()
}

// match reports whether rel (relative to the scan root) is matched by these
// rules: matched is false when no rule applies, ignored is the last rule's verdict.
func (r *ignoreRules) match(rel string, isDir bool) (ignored, matched bool) {
	local := rel
	if r.dir != "" {
		var ok bool
		local, ok = strings.CutPrefix(rel, r.dir+"/")
		if !ok {
			return false, false
		}
	}
	base := path.Base(local)
	for _, rule := range r.rules {
		if rule.dirOnly && !isDir {
			continue
		}
		target := base
		if rule.anchored {
			target = local
		}
		if rule.re.MatchString(target) {
			ignored, matched = !rule.negate, true
		}
	}
	return ignored, matched
}

// ignoreStack is the set of .gitignore files that apply to the current folder,
// shallowest first. Deeper files take precedence, as in git.
type ignoreStack []*ignoreRules

func (s ignoreStack) ignored(rel string, isDir bool) bool {
	for i := len(s) - 1; i >= 0; i-- {
		if ign, ok := s[i].match(rel, isDir); ok {
			return ign
		}
	}
	return false
}

// loadIgnore reads the .gitignore in folder abs (and, at the root, the
// repository's .git/info/exclude). It returns nil when there is none.
func loadIgnore(abs, rel string, root bool) *ignoreRules {
	data, _ := os.ReadFile(filepath.Join(abs, ".gitignore"))
	if root {
		if extra, err := os.ReadFile(filepath.Join(abs, ".git", "info", "exclude")); err == nil {
			data = append(append(extra, '\n'), data...)
		}
	}
	if len(data) == 0 {
		return nil
	}
	r := parseIgnore(rel, data)
	if len(r.rules) == 0 {
		return nil
	}
	return r
}
