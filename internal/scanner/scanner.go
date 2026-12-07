// Package scanner extracts module imports and the symbols they bring in from
// JavaScript and TypeScript source files, using tree-sitter.
//
// It is a syntax-level scanner: it does not type-check or resolve modules.
// See docs/adr/0005-symbol-level-code-references.md.
package scanner

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	sitter "github.com/tree-sitter/go-tree-sitter"
	javascript "github.com/tree-sitter/tree-sitter-javascript/bindings/go"
	typescript "github.com/tree-sitter/tree-sitter-typescript/bindings/go"
)

// Kind describes how a module is referenced.
type Kind string

// Kinds of module reference.
const (
	KindESM      Kind = "esm"      // import ... from 'x' / import 'x'
	KindReexport Kind = "reexport" // export ... from 'x'
	KindCJS      Kind = "cjs"      // require('x'), import x = require('x')
	KindDynamic  Kind = "dynamic"  // import('x')
)

// Symbol names with a special meaning.
const (
	SymbolDefault   = "default" // default import / export
	SymbolNamespace = "*"       // namespace import, star re-export, or whole-module CJS use
)

// Import is a single reference from a source file to a module.
type Import struct {
	// Specifier is the module specifier exactly as written, e.g. "lodash/merge".
	Specifier string `json:"specifier"`
	// Package is the npm package name for bare specifiers ("lodash", "@scope/pkg").
	// Empty for relative paths, URLs and Node.js built-ins.
	Package string `json:"package,omitempty"`
	Kind    Kind   `json:"kind"`
	// Symbols are the imported names as exported by the module (not local aliases).
	// Empty for side-effect imports such as `import 'x'`.
	Symbols []string `json:"symbols,omitempty"`
	// TypeOnly is true when the whole import is erased at runtime (`import type`).
	TypeOnly bool `json:"typeOnly,omitempty"`
	// Line is the 1-based line of the reference.
	Line int `json:"line"`
}

// Lang is a grammar supported by the scanner.
type Lang int

// Supported grammars.
const (
	LangJavaScript Lang = iota // .js .jsx .mjs .cjs
	LangTypeScript             // .ts .mts .cts
	LangTSX                    // .tsx
)

// ErrUnsupported is returned for file extensions the scanner does not handle.
var ErrUnsupported = errors.New("scanner: unsupported file type")

// LangFor returns the grammar for a file path based on its extension.
func LangFor(path string) (Lang, error) {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".js", ".jsx", ".mjs", ".cjs":
		return LangJavaScript, nil
	case ".ts", ".mts", ".cts":
		return LangTypeScript, nil
	case ".tsx":
		return LangTSX, nil
	default:
		return 0, ErrUnsupported
	}
}

// Scanner parses source files. A Scanner is not safe for concurrent use;
// create one per goroutine. Call Close when done to release C memory.
type Scanner struct {
	parser *sitter.Parser
	langs  map[Lang]*sitter.Language
}

// New returns a ready-to-use Scanner.
func New() *Scanner {
	return &Scanner{
		parser: sitter.NewParser(),
		langs: map[Lang]*sitter.Language{
			LangJavaScript: sitter.NewLanguage(javascript.Language()),
			LangTypeScript: sitter.NewLanguage(typescript.LanguageTypescript()),
			LangTSX:        sitter.NewLanguage(typescript.LanguageTSX()),
		},
	}
}

// Close releases the underlying parser.
func (s *Scanner) Close() {
	if s.parser != nil {
		s.parser.Close()
		s.parser = nil
	}
}

// Scan parses src with the given grammar and returns every module reference
// in source order.
func (s *Scanner) Scan(lang Lang, src []byte) ([]Import, error) {
	language, ok := s.langs[lang]
	if !ok {
		return nil, fmt.Errorf("scanner: unknown language %d", lang)
	}
	if err := s.parser.SetLanguage(language); err != nil {
		return nil, fmt.Errorf("scanner: set language: %w", err)
	}
	tree := s.parser.Parse(src, nil)
	if tree == nil {
		return nil, errors.New("scanner: parse cancelled")
	}
	defer tree.Close()

	v := visitor{src: src}
	root := tree.RootNode()
	cursor := root.Walk()
	defer cursor.Close()
	for {
		v.visit(cursor.Node())
		if cursor.GotoFirstChild() {
			continue
		}
		for !cursor.GotoNextSibling() {
			if !cursor.GotoParent() {
				return v.out, nil
			}
		}
	}
}

type visitor struct {
	src []byte
	out []Import
}

func (v *visitor) visit(n *sitter.Node) {
	switch n.Kind() {
	case "import_statement":
		v.importStatement(n)
	case "export_statement":
		v.exportStatement(n)
	case "call_expression":
		v.callExpression(n)
	}
}

// import_statement covers: import x from 'm'; import {a as b} from 'm';
// import * as ns from 'm'; import 'm'; import type {T} from 'm';
// and TypeScript's `import x = require('m')`.
func (v *visitor) importStatement(n *sitter.Node) {
	typeOnly := hasKeyword(n, "type") || hasKeyword(n, "typeof")

	if req := childOfKind(n, "import_require_clause"); req != nil {
		if spec, ok := v.stringValue(req.ChildByFieldName("source")); ok {
			v.add(spec, KindCJS, []string{SymbolNamespace}, typeOnly, n)
		}
		return
	}

	spec, ok := v.stringValue(n.ChildByFieldName("source"))
	if !ok {
		return
	}
	var symbols []string
	allTypes := true // every named specifier is `type X`
	named := 0
	if clause := childOfKind(n, "import_clause"); clause != nil {
		for i := uint(0); i < clause.NamedChildCount(); i++ {
			c := clause.NamedChild(i)
			switch c.Kind() {
			case "identifier":
				symbols = append(symbols, SymbolDefault)
				allTypes = false
			case "namespace_import":
				symbols = append(symbols, SymbolNamespace)
				allTypes = false
			case "named_imports":
				for j := uint(0); j < c.NamedChildCount(); j++ {
					sp := c.NamedChild(j)
					if sp.Kind() != "import_specifier" {
						continue
					}
					named++
					if !hasKeyword(sp, "type") && !hasKeyword(sp, "typeof") {
						allTypes = false
					}
					if name := v.moduleExportName(sp.ChildByFieldName("name")); name != "" {
						symbols = append(symbols, name)
					}
				}
			}
		}
	} else {
		allTypes = false // side-effect import
	}
	if named > 0 && allTypes {
		typeOnly = true
	}
	v.add(spec, KindESM, symbols, typeOnly, n)
}

// export_statement with a source: export * from 'm'; export * as ns from 'm';
// export {a, b as c} from 'm'; export type {T} from 'm'.
func (v *visitor) exportStatement(n *sitter.Node) {
	spec, ok := v.stringValue(n.ChildByFieldName("source"))
	if !ok {
		return // local export, not a module reference
	}
	typeOnly := hasKeyword(n, "type")
	var symbols []string
	if clause := childOfKind(n, "export_clause"); clause != nil {
		for i := uint(0); i < clause.NamedChildCount(); i++ {
			sp := clause.NamedChild(i)
			if sp.Kind() != "export_specifier" {
				continue
			}
			if name := v.moduleExportName(sp.ChildByFieldName("name")); name != "" {
				symbols = append(symbols, name)
			}
		}
	} else {
		symbols = []string{SymbolNamespace} // export * / export * as ns
	}
	v.add(spec, KindReexport, symbols, typeOnly, n)
}

// call_expression covers require('m') and dynamic import('m').
func (v *visitor) callExpression(n *sitter.Node) {
	fn := n.ChildByFieldName("function")
	args := n.ChildByFieldName("arguments")
	if fn == nil || args == nil || args.NamedChildCount() == 0 {
		return
	}
	spec, ok := v.stringValue(args.NamedChild(0))
	if !ok {
		return // computed specifier: cannot be resolved statically
	}
	switch {
	case fn.Kind() == "import":
		v.add(spec, KindDynamic, []string{SymbolNamespace}, false, n)
	case fn.Kind() == "identifier" && fn.Utf8Text(v.src) == "require":
		v.add(spec, KindCJS, v.requireSymbols(n), false, n)
	}
}

// requireSymbols infers which exports a require() call uses from its context:
//
//	const { a, b: c } = require('m')  -> [a b]
//	require('m').a                    -> [a]
//	const m = require('m')            -> [*]
func (v *visitor) requireSymbols(call *sitter.Node) []string {
	parent := call.Parent()
	if parent == nil {
		return []string{SymbolNamespace}
	}
	switch parent.Kind() {
	case "member_expression":
		if prop := parent.ChildByFieldName("property"); prop != nil {
			return []string{prop.Utf8Text(v.src)}
		}
	case "variable_declarator":
		name := parent.ChildByFieldName("name")
		if name != nil && name.Kind() == "object_pattern" {
			if syms := v.objectPatternKeys(name); len(syms) > 0 {
				return syms
			}
		}
	}
	return []string{SymbolNamespace}
}

func (v *visitor) objectPatternKeys(p *sitter.Node) []string {
	var keys []string
	for i := uint(0); i < p.NamedChildCount(); i++ {
		c := p.NamedChild(i)
		switch c.Kind() {
		case "shorthand_property_identifier_pattern":
			keys = append(keys, c.Utf8Text(v.src))
		case "pair_pattern":
			if k := c.ChildByFieldName("key"); k != nil {
				keys = append(keys, unquote(k.Utf8Text(v.src)))
			}
		case "object_assignment_pattern":
			if l := c.ChildByFieldName("left"); l != nil {
				keys = append(keys, l.Utf8Text(v.src))
			}
		case "rest_pattern":
			return []string{SymbolNamespace} // ...rest may use anything
		}
	}
	return keys
}

func (v *visitor) moduleExportName(n *sitter.Node) string {
	if n == nil {
		return ""
	}
	return unquote(n.Utf8Text(v.src))
}

// stringValue returns the content of a string literal node, or of a template
// string without substitutions.
func (v *visitor) stringValue(n *sitter.Node) (string, bool) {
	if n == nil {
		return "", false
	}
	switch n.Kind() {
	case "string":
		return unquote(n.Utf8Text(v.src)), true
	case "template_string":
		if childOfKind(n, "template_substitution") != nil {
			return "", false
		}
		return strings.Trim(n.Utf8Text(v.src), "`"), true
	}
	return "", false
}

func (v *visitor) add(spec string, kind Kind, symbols []string, typeOnly bool, n *sitter.Node) {
	pkg, _ := PackageName(spec)
	v.out = append(v.out, Import{
		Specifier: spec,
		Package:   pkg,
		Kind:      kind,
		Symbols:   symbols,
		TypeOnly:  typeOnly,
		Line:      int(n.StartPosition().Row) + 1,
	})
}

// hasKeyword reports whether n has a direct anonymous child token equal to kw.
func hasKeyword(n *sitter.Node, kw string) bool {
	for i := uint(0); i < n.ChildCount(); i++ {
		c := n.Child(i)
		if !c.IsNamed() && c.Kind() == kw {
			return true
		}
	}
	return false
}

func childOfKind(n *sitter.Node, kind string) *sitter.Node {
	for i := uint(0); i < n.NamedChildCount(); i++ {
		if c := n.NamedChild(i); c.Kind() == kind {
			return c
		}
	}
	return nil
}

func unquote(s string) string {
	if len(s) >= 2 {
		if q := s[0]; (q == '\'' || q == '"' || q == '`') && s[len(s)-1] == q {
			return s[1 : len(s)-1]
		}
	}
	return s
}
