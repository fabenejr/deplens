// Package apidiff compares the public TypeScript API of two versions of a
// package, read from the declaration files in their tarballs, and keeps the
// differences that touch symbols the repository's code uses (ADR-0006).
//
// It is syntax-level, like the scanner: declarations are compared as
// normalized text, members of classes, interfaces, enums and namespaces one
// by one. It does not type-check.
package apidiff

import (
	"encoding/json"
	"path"
	"regexp"
	"sort"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	typescript "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

// Symbol kinds.
const (
	KindFunction  = "function"
	KindClass     = "class"
	KindInterface = "interface"
	KindType      = "type"
	KindEnum      = "enum"
	KindVariable  = "variable"
	KindNamespace = "namespace"
	KindUnknown   = "unknown"
)

// Symbol is one export: its kind, its declaration without the body, and its
// members when it has a body.
type Symbol struct {
	Name    string            `json:"name"`
	Kind    string            `json:"kind"`
	Sig     string            `json:"sig"`
	Members map[string]string `json:"members,omitempty"`
}

// API is the exported surface of a package's types entry.
type API struct {
	Entry   string             `json:"entry,omitempty"`
	Symbols map[string]*Symbol `json:"symbols"`
	// Unsupported says why the API could not be read; Symbols is then empty.
	Unsupported string `json:"unsupported,omitempty"`
	// Partial is true when some re-exports could not be followed (another
	// package, a missing file, or the depth limit).
	Partial bool `json:"partial,omitempty"`
}

// Bounds for following re-exports.
const (
	maxFiles = 400
	maxDepth = 12
)

// Extract reads the API of a package from its files (paths inside the
// package) and its package.json text. name is the package name, used for
// declaration files that wrap everything in `declare module "name"`.
func Extract(name string, files map[string]string) *API {
	entry, reason := typesEntry(files)
	if reason != "" {
		return &API{Symbols: map[string]*Symbol{}, Unsupported: reason}
	}
	p := sitter.NewParser()
	defer p.Close()
	if err := p.SetLanguage(sitter.NewLanguage(typescript.LanguageTypescript())); err != nil {
		return &API{Symbols: map[string]*Symbol{}, Unsupported: "cannot load the TypeScript grammar"}
	}
	x := &extractor{parser: p, files: files, pkg: name, modules: map[string]*module{}}
	m := x.module(entry, 0)
	api := &API{Entry: entry, Symbols: m.exports, Partial: x.partial}
	if m.exportEquals {
		api.Symbols = map[string]*Symbol{}
		api.Unsupported = "the types use `export =`, which deplens does not compare yet"
	}
	return api
}

// typesEntry finds the declaration file of the package's main entry.
func typesEntry(files map[string]string) (string, string) {
	var pj struct {
		Types   string          `json:"types"`
		Typings string          `json:"typings"`
		Main    string          `json:"main"`
		Exports json.RawMessage `json:"exports"`
	}
	raw, ok := files["package.json"]
	if !ok || json.Unmarshal([]byte(raw), &pj) != nil {
		return "", "the package has no readable package.json"
	}
	var candidates []string
	for _, c := range []string{pj.Types, pj.Typings, exportsTypes(pj.Exports)} {
		if c != "" {
			candidates = append(candidates, c)
		}
	}
	if pj.Main != "" {
		candidates = append(candidates, declarationFor(pj.Main)...)
	}
	candidates = append(candidates, "index.d.ts")
	for _, c := range candidates {
		c = path.Clean(strings.TrimPrefix(strings.ReplaceAll(c, `\`, "/"), "./"))
		if !strings.HasSuffix(c, ".ts") && !strings.HasSuffix(c, ".mts") && !strings.HasSuffix(c, ".cts") {
			c += ".d.ts"
		}
		if _, ok := files[c]; ok {
			return c, ""
		}
		if _, ok := files[strings.TrimSuffix(c, ".d.ts")+"/index.d.ts"]; ok {
			return strings.TrimSuffix(c, ".d.ts") + "/index.d.ts", ""
		}
	}
	return "", "the package ships no type declarations (types may come from @types)"
}

// exportsTypes finds the "types" condition of the "." export.
func exportsTypes(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	if dot, ok := m["."]; ok {
		return conditionTypes(dot, 0)
	}
	for k := range m {
		if strings.HasPrefix(k, ".") {
			return "" // subpaths only, without "."
		}
	}
	return conditionTypes(raw, 0)
}

func conditionTypes(raw json.RawMessage, depth int) string {
	if depth > 6 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		if strings.HasSuffix(s, ".d.ts") || strings.HasSuffix(s, ".d.mts") || strings.HasSuffix(s, ".d.cts") {
			return s
		}
		return ""
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return ""
	}
	if t, ok := m["types"]; ok {
		if v := conditionTypes(t, depth+1); v != "" {
			return v
		}
	}
	for _, k := range []string{"import", "require", "node", "default"} {
		if c, ok := m[k]; ok {
			if v := conditionTypes(c, depth+1); v != "" {
				return v
			}
		}
	}
	return ""
}

// declarationFor maps a JavaScript path to the declaration files next to it.
func declarationFor(js string) []string {
	for ext, d := range map[string]string{".mjs": ".d.mts", ".cjs": ".d.cts", ".js": ".d.ts"} {
		if strings.HasSuffix(js, ext) {
			return []string{strings.TrimSuffix(js, ext) + d}
		}
	}
	return []string{js + ".d.ts", js + "/index.d.ts"}
}

type module struct {
	exports      map[string]*Symbol
	exportEquals bool
}

type extractor struct {
	parser  *sitter.Parser
	files   map[string]string
	pkg     string
	modules map[string]*module
	partial bool
	visited int
}

// binding is a name a file imports from another module.
type binding struct{ file, name string }

func (x *extractor) module(file string, depth int) *module {
	if m, ok := x.modules[file]; ok {
		return m // also breaks cycles: the module is registered before it is read
	}
	m := &module{exports: map[string]*Symbol{}}
	x.modules[file] = m
	x.visited++
	if depth > maxDepth || x.visited > maxFiles {
		x.partial = true
		return m
	}
	src := []byte(x.files[file])
	tree := x.parser.Parse(src, nil)
	if tree == nil {
		x.partial = true
		return m
	}
	defer tree.Close()
	stmts := statements(tree.RootNode())
	if body := x.ambientModule(tree.RootNode(), src); body != nil && !hasExports(stmts) {
		stmts = statements(body)
	}

	f := &fileScope{x: x, file: file, depth: depth, src: src, locals: map[string]*Symbol{}, imports: map[string]binding{}, mod: m}
	var deferred []func()
	for _, n := range stmts {
		deferred = append(deferred, f.statement(n)...)
	}
	for _, d := range deferred {
		d()
	}
	return m
}

func statements(n *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for i := uint(0); i < n.NamedChildCount(); i++ {
		out = append(out, n.NamedChild(i))
	}
	return out
}

func hasExports(stmts []*sitter.Node) bool {
	for _, n := range stmts {
		if n.Kind() == "export_statement" {
			return true
		}
	}
	return false
}

// ambientModule returns the body of `declare module "<pkg>" { ... }`.
func (x *extractor) ambientModule(root *sitter.Node, src []byte) *sitter.Node {
	for i := uint(0); i < root.NamedChildCount(); i++ {
		n := root.NamedChild(i)
		if n.Kind() != "ambient_declaration" {
			continue
		}
		mod := childOfKind(n, "module")
		if mod == nil {
			continue
		}
		if name := mod.ChildByFieldName("name"); name != nil && unquote(name.Utf8Text(src)) == x.pkg {
			return mod.ChildByFieldName("body")
		}
	}
	return nil
}

type fileScope struct {
	x       *extractor
	file    string
	depth   int
	src     []byte
	locals  map[string]*Symbol
	imports map[string]binding
	mod     *module
}

// statement records one top-level statement. Exports that refer to names
// are resolved after the whole file is read, so order does not matter.
func (f *fileScope) statement(n *sitter.Node) []func() {
	switch n.Kind() {
	case "import_statement":
		f.importStatement(n)
	case "export_statement":
		return f.exportStatement(n)
	default:
		for _, s := range f.declarations(n) {
			merge(f.locals, s)
		}
	}
	return nil
}

func (f *fileScope) importStatement(n *sitter.Node) {
	spec := unquote(text(n.ChildByFieldName("source"), f.src))
	target, ok := f.resolve(spec)
	if !ok {
		return
	}
	clause := childOfKind(n, "import_clause")
	if clause == nil {
		return
	}
	for i := uint(0); i < clause.NamedChildCount(); i++ {
		c := clause.NamedChild(i)
		switch c.Kind() {
		case "identifier":
			f.imports[c.Utf8Text(f.src)] = binding{target, "default"}
		case "named_imports":
			for j := uint(0); j < c.NamedChildCount(); j++ {
				sp := c.NamedChild(j)
				if sp.Kind() != "import_specifier" {
					continue
				}
				name := text(sp.ChildByFieldName("name"), f.src)
				local := name
				if a := sp.ChildByFieldName("alias"); a != nil {
					local = a.Utf8Text(f.src)
				}
				f.imports[local] = binding{target, name}
			}
		case "namespace_import":
			if id := childOfKind(c, "identifier"); id != nil {
				f.imports[id.Utf8Text(f.src)] = binding{target, "*"}
			}
		}
	}
}

func (f *fileScope) exportStatement(n *sitter.Node) []func() {
	if hasToken(n, "=") {
		f.mod.exportEquals = true
		return nil
	}
	isDefault := hasToken(n, "default")
	if d := n.ChildByFieldName("declaration"); d != nil {
		for _, s := range f.declarations(d) {
			merge(f.locals, s)
			if isDefault {
				c := *s
				c.Name = "default"
				merge(f.mod.exports, &c)
			} else {
				merge(f.mod.exports, s)
			}
		}
		return nil
	}
	if v := n.ChildByFieldName("value"); v != nil && isDefault {
		if v.Kind() == "identifier" {
			name := v.Utf8Text(f.src)
			return []func(){func() { f.export(name, "default") }}
		}
		merge(f.mod.exports, &Symbol{Name: "default", Kind: KindVariable, Sig: normalize(v, f.src)})
		return nil
	}

	source := n.ChildByFieldName("source")
	clause := childOfKind(n, "export_clause")
	if source == nil {
		if clause == nil {
			return nil
		}
		var out []func()
		for _, sp := range specifiers(clause) {
			name, alias := f.specifier(sp)
			out = append(out, func() { f.export(name, alias) })
		}
		return out
	}

	target, ok := f.resolve(unquote(source.Utf8Text(f.src)))
	if !ok {
		f.x.partial = true
		return nil
	}
	sub := f.x.module(target, f.depth+1)
	switch {
	case clause != nil:
		for _, sp := range specifiers(clause) {
			name, alias := f.specifier(sp)
			if s, ok := sub.exports[name]; ok {
				c := *s
				c.Name = alias
				merge(f.mod.exports, &c)
			} else {
				f.x.partial = true
			}
		}
	case childOfKind(n, "namespace_export") != nil:
		alias := text(childOfKind(childOfKind(n, "namespace_export"), "identifier"), f.src)
		merge(f.mod.exports, namespaceOf(alias, sub))
	default: // export * from
		for name, s := range sub.exports {
			if name != "default" {
				if _, own := f.mod.exports[name]; !own {
					f.mod.exports[name] = s
				}
			}
		}
	}
	return nil
}

func namespaceOf(alias string, m *module) *Symbol {
	s := &Symbol{Name: alias, Kind: KindNamespace, Sig: "namespace " + alias, Members: map[string]string{}}
	for name, e := range m.exports {
		s.Members[name] = e.Sig
	}
	return s
}

// export publishes a local or imported name under alias.
func (f *fileScope) export(name, alias string) {
	if s, ok := f.locals[name]; ok {
		c := *s
		c.Name = alias
		merge(f.mod.exports, &c)
		return
	}
	if b, ok := f.imports[name]; ok {
		sub := f.x.module(b.file, f.depth+1)
		if b.name == "*" {
			merge(f.mod.exports, namespaceOf(alias, sub))
			return
		}
		if s, ok := sub.exports[b.name]; ok {
			c := *s
			c.Name = alias
			merge(f.mod.exports, &c)
			return
		}
	}
	f.x.partial = true
}

func specifiers(clause *sitter.Node) []*sitter.Node {
	var out []*sitter.Node
	for i := uint(0); i < clause.NamedChildCount(); i++ {
		if c := clause.NamedChild(i); c.Kind() == "export_specifier" {
			out = append(out, c)
		}
	}
	return out
}

func (f *fileScope) specifier(sp *sitter.Node) (name, alias string) {
	name = unquote(text(sp.ChildByFieldName("name"), f.src))
	alias = name
	if a := sp.ChildByFieldName("alias"); a != nil {
		alias = unquote(a.Utf8Text(f.src))
	}
	return name, alias
}

// resolve maps a relative module specifier to a declaration file of the
// package; other packages are not followed.
func (f *fileScope) resolve(spec string) (string, bool) {
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") && spec != "." && spec != ".." {
		return "", false
	}
	base := path.Join(path.Dir(f.file), spec)
	if strings.HasPrefix(base, "../") || base == ".." {
		return "", false
	}
	var cands []string
	switch {
	case strings.HasSuffix(base, ".d.ts"), strings.HasSuffix(base, ".d.mts"), strings.HasSuffix(base, ".d.cts"):
		cands = []string{base}
	case strings.HasSuffix(base, ".js"):
		cands = []string{strings.TrimSuffix(base, ".js") + ".d.ts"}
	case strings.HasSuffix(base, ".mjs"):
		cands = []string{strings.TrimSuffix(base, ".mjs") + ".d.mts"}
	case strings.HasSuffix(base, ".cjs"):
		cands = []string{strings.TrimSuffix(base, ".cjs") + ".d.cts"}
	}
	cands = append(cands, base+".d.ts", base+".d.mts", base+".d.cts", base+"/index.d.ts")
	for _, c := range cands {
		if _, ok := f.x.files[c]; ok {
			return c, true
		}
	}
	return "", false
}

// declarations returns the symbols a declaration statement introduces.
func (f *fileScope) declarations(n *sitter.Node) []*Symbol {
	if n.Kind() == "ambient_declaration" {
		if c := n.NamedChild(0); c != nil && c.Kind() != "statement_block" && c.Kind() != "module" {
			return f.declarations(c)
		}
		return nil
	}
	name := func() string { return unquote(text(n.ChildByFieldName("name"), f.src)) }
	switch n.Kind() {
	case "function_signature", "function_declaration":
		return []*Symbol{{Name: name(), Kind: KindFunction, Sig: normalize(n, f.src)}}
	case "class_declaration", "abstract_class_declaration", "class":
		return []*Symbol{f.withBody(name(), KindClass, n)}
	case "interface_declaration":
		return []*Symbol{f.withBody(name(), KindInterface, n)}
	case "enum_declaration":
		return []*Symbol{f.withBody(name(), KindEnum, n)}
	case "internal_module", "module":
		if name() == "" || strings.HasPrefix(text(n.ChildByFieldName("name"), f.src), `"`) {
			return nil
		}
		return []*Symbol{f.withBody(name(), KindNamespace, n)}
	case "type_alias_declaration":
		return []*Symbol{{Name: name(), Kind: KindType, Sig: normalize(n, f.src)}}
	case "lexical_declaration", "variable_declaration":
		var out []*Symbol
		keyword := "const"
		if c := n.Child(0); c != nil {
			keyword = c.Kind()
		}
		for i := uint(0); i < n.NamedChildCount(); i++ {
			d := n.NamedChild(i)
			if d.Kind() != "variable_declarator" {
				continue
			}
			nm := text(d.ChildByFieldName("name"), f.src)
			if nm == "" {
				continue
			}
			out = append(out, &Symbol{Name: nm, Kind: KindVariable, Sig: keyword + " " + normalize(d, f.src)})
		}
		return out
	}
	return nil
}

// withBody splits a declaration into its header and its members.
func (f *fileScope) withBody(name, kind string, n *sitter.Node) *Symbol {
	s := &Symbol{Name: name, Kind: kind}
	body := n.ChildByFieldName("body")
	if body == nil {
		s.Sig = normalize(n, f.src)
		return s
	}
	s.Sig = normalizeRange(n, f.src, n.StartByte(), body.StartByte())
	s.Members = map[string]string{}
	if kind == KindNamespace {
		for i := uint(0); i < body.NamedChildCount(); i++ {
			st := body.NamedChild(i)
			if st.Kind() == "export_statement" {
				if d := st.ChildByFieldName("declaration"); d != nil {
					st = d
				}
			}
			for _, d := range f.declarations(st) {
				addMember(s.Members, d.Name, d.Sig+membersText(d))
			}
		}
		return s
	}
	for i := uint(0); i < body.NamedChildCount(); i++ {
		m := body.NamedChild(i)
		if m.Kind() == "comment" {
			continue
		}
		addMember(s.Members, memberKey(m, f.src), normalize(m, f.src))
	}
	return s
}

func membersText(s *Symbol) string {
	if len(s.Members) == 0 {
		return ""
	}
	keys := sortedKeys(s.Members)
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = s.Members[k]
	}
	return " { " + strings.Join(parts, "; ") + " }"
}

func addMember(m map[string]string, key, sig string) {
	if old, ok := m[key]; ok {
		m[key] = old + "; " + sig // overloads
		return
	}
	m[key] = sig
}

// memberKey names a class, interface or enum member.
func memberKey(m *sitter.Node, src []byte) string {
	if n := m.ChildByFieldName("name"); n != nil {
		key := unquote(n.Utf8Text(src))
		if hasToken(m, "static") {
			key = "static " + key
		}
		if hasToken(m, "get") {
			key = "get " + key
		} else if hasToken(m, "set") {
			key = "set " + key
		}
		return key
	}
	switch m.Kind() {
	case "index_signature":
		return "[index]"
	case "call_signature":
		return "()"
	case "construct_signature":
		return "new()"
	case "property_identifier", "identifier":
		return m.Utf8Text(src)
	}
	return m.Kind()
}

// merge adds s to m; a second declaration with the same name (overloads,
// interface merging) is folded into the first.
func merge(m map[string]*Symbol, s *Symbol) {
	if s.Name == "" {
		return
	}
	old, ok := m[s.Name]
	if !ok {
		m[s.Name] = s
		return
	}
	c := *old
	if c.Sig != s.Sig {
		c.Sig += "; " + s.Sig
	}
	if len(s.Members) > 0 {
		mm := map[string]string{}
		for k, v := range c.Members {
			mm[k] = v
		}
		for k, v := range s.Members {
			addMember(mm, k, v)
		}
		c.Members = mm
	}
	m[s.Name] = &c
}

func childOfKind(n *sitter.Node, kind string) *sitter.Node {
	if n == nil {
		return nil
	}
	for i := uint(0); i < n.NamedChildCount(); i++ {
		if c := n.NamedChild(i); c.Kind() == kind {
			return c
		}
	}
	return nil
}

// hasToken reports whether n has a direct anonymous child token tok.
func hasToken(n *sitter.Node, tok string) bool {
	for i := uint(0); i < n.ChildCount(); i++ {
		if c := n.Child(i); !c.IsNamed() && c.Kind() == tok {
			return true
		}
	}
	return false
}

func text(n *sitter.Node, src []byte) string {
	if n == nil {
		return ""
	}
	return n.Utf8Text(src)
}

func unquote(s string) string {
	if len(s) >= 2 && (s[0] == '"' || s[0] == '\'') && s[len(s)-1] == s[0] {
		return s[1 : len(s)-1]
	}
	return s
}

var (
	spaceRE  = regexp.MustCompile(`\s+`)
	prefixRE = regexp.MustCompile(`^(?:(?:export|declare|default)\s+)+`)
)

// normalize is n's source without comments, with whitespace collapsed and
// without export/declare keywords, so formatting changes do not count.
func normalize(n *sitter.Node, src []byte) string {
	return normalizeRange(n, src, n.StartByte(), n.EndByte())
}

func normalizeRange(n *sitter.Node, src []byte, start, end uint) string {
	var comments [][2]uint
	var walk func(*sitter.Node)
	walk = func(c *sitter.Node) {
		if c.Kind() == "comment" {
			comments = append(comments, [2]uint{c.StartByte(), c.EndByte()})
			return
		}
		for i := uint(0); i < c.NamedChildCount(); i++ {
			walk(c.NamedChild(i))
		}
	}
	walk(n)
	sort.Slice(comments, func(i, j int) bool { return comments[i][0] < comments[j][0] })
	var b strings.Builder
	pos := start
	for _, c := range comments {
		if c[1] <= pos || c[0] >= end {
			continue
		}
		if c[0] > pos {
			b.Write(src[pos:c[0]])
		}
		b.WriteByte(' ')
		pos = c[1]
	}
	if pos < end {
		b.Write(src[pos:end])
	}
	s := strings.TrimSpace(spaceRE.ReplaceAllString(b.String(), " "))
	s = strings.TrimRight(s, ";, ")
	return prefixRE.ReplaceAllString(s, "")
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
