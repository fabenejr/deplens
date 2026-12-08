package nodeplan

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// Dependency sections of package.json that deplens edits. Peers are only
// touched when a package is removed or replaced: a workspace's peer range is
// a promise to its consumers, not an install instruction.
const (
	SectionProd     = "dependencies"
	SectionDev      = "devDependencies"
	SectionOptional = "optionalDependencies"
	SectionPeer     = "peerDependencies"
)

var installSections = []string{SectionProd, SectionDev, SectionOptional}
var allSections = []string{SectionProd, SectionDev, SectionOptional, SectionPeer}

// manifest is a package.json kept as bytes; every edit re-parses so spans
// stay valid.
type manifest struct {
	src []byte
}

// deps returns the specifier of name in each section that declares it.
func (m *manifest) deps(name string, sections []string) (map[string]string, error) {
	root, err := parseJSON(m.src)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, sec := range sections {
		if mem := root.member(sec).valueMember(name); mem != nil && mem.value.kind == '"' {
			out[sec] = mem.value.str
		}
	}
	return out, nil
}

func (m *jsonMember) valueMember(key string) *jsonMember {
	if m == nil {
		return nil
	}
	return m.value.member(key)
}

// set replaces the specifier of name in section. It reports whether the
// dependency existed.
func (m *manifest) set(section, name, spec string) (bool, error) {
	root, err := parseJSON(m.src)
	if err != nil {
		return false, err
	}
	mem := root.member(section).valueMember(name)
	if mem == nil {
		return false, nil
	}
	m.src = splice(m.src, mem.value.start, mem.value.end, quote(spec))
	return true, nil
}

// remove deletes name from section, with its comma and line.
func (m *manifest) remove(section, name string) (bool, error) {
	root, err := parseJSON(m.src)
	if err != nil {
		return false, err
	}
	sec := root.member(section)
	if sec == nil || sec.value.kind != '{' {
		return false, nil
	}
	obj := sec.value
	i := -1
	for j := range obj.members {
		if obj.members[j].key == name {
			i = j
		}
	}
	if i < 0 {
		return false, nil
	}
	switch {
	case len(obj.members) == 1:
		m.src = splice(m.src, obj.start+1, obj.end-1, nil) // leaves {}
	case i < len(obj.members)-1:
		m.src = splice(m.src, obj.members[i].keyStart, obj.members[i+1].keyStart, nil)
	default:
		m.src = splice(m.src, obj.members[i-1].value.end, obj.members[i].value.end, nil)
	}
	return true, nil
}

// add inserts name: spec into section, which must exist. It keeps the
// section sorted when it already is (npm and pnpm sort them) and copies the
// indentation of its neighbours.
func (m *manifest) add(section, name, spec string) error {
	root, err := parseJSON(m.src)
	if err != nil {
		return err
	}
	sec := root.member(section)
	if sec == nil || sec.value.kind != '{' {
		return m.addSection(root, section, name, spec)
	}
	obj := sec.value
	entry := append(append(quote(name), ':', ' '), quote(spec)...)
	if len(obj.members) == 0 {
		indent := lineIndent(m.src, sec.keyStart)
		nl := newline(m.src)
		ins := append([]byte(nl+indent+detectIndentUnit(m.src)), entry...)
		ins = append(ins, []byte(nl+indent)...)
		m.src = splice(m.src, obj.start+1, obj.end-1, ins)
		return nil
	}
	keys := make([]string, len(obj.members))
	for i, mem := range obj.members {
		keys[i] = mem.key
	}
	pos := len(keys) // append at the end unless sorted
	if sort.StringsAreSorted(keys) {
		pos = sort.SearchStrings(keys, name)
	}
	sep := []byte("," + newline(m.src) + lineIndent(m.src, obj.members[0].keyStart))
	if pos < len(keys) {
		at := obj.members[pos].keyStart
		m.src = splice(m.src, at, at, append(entry, sep...))
	} else {
		at := obj.members[len(keys)-1].value.end
		m.src = splice(m.src, at, at, append(sep, entry...))
	}
	return nil
}

// addSection appends a new section with one entry at the end of the object.
func (m *manifest) addSection(root *jsonValue, section, name, spec string) error {
	if root.kind != '{' || len(root.members) == 0 {
		return fmt.Errorf("package.json is not an object with fields")
	}
	nl, unit := newline(m.src), detectIndentUnit(m.src)
	last := root.members[len(root.members)-1]
	indent := lineIndent(m.src, last.keyStart)
	var b bytes.Buffer
	b.WriteString("," + nl + indent)
	b.Write(quote(section))
	b.WriteString(": {" + nl + indent + unit)
	b.Write(quote(name))
	b.WriteString(": ")
	b.Write(quote(spec))
	b.WriteString(nl + indent + "}")
	m.src = splice(m.src, last.value.end, last.value.end, b.Bytes())
	return nil
}

func splice(src []byte, start, end int, ins []byte) []byte {
	out := make([]byte, 0, len(src)-(end-start)+len(ins))
	out = append(out, src[:start]...)
	out = append(out, ins...)
	return append(out, src[end:]...)
}

func quote(s string) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // a string always encodes
	return bytes.TrimRight(b.Bytes(), "\n")
}

// lineIndent returns the whitespace before offset on its line.
func lineIndent(src []byte, offset int) string {
	i := offset
	for i > 0 && (src[i-1] == ' ' || src[i-1] == '\t') {
		i--
	}
	return string(src[i:offset])
}

func newline(src []byte) string {
	if bytes.Contains(src, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

// detectIndentUnit returns the indentation of the first indented line.
func detectIndentUnit(src []byte) string {
	for _, line := range strings.Split(string(src), "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		if trimmed != "" && len(trimmed) < len(line) {
			return line[:len(line)-len(trimmed)]
		}
	}
	return "  "
}
