package model

// ImportKind describes how source code refers to a module. Each ecosystem
// names its own kinds.
type ImportKind string

// Symbol names with a special meaning.
const (
	SymbolDefault   = "default" // the module's default export
	SymbolNamespace = "*"       // the whole module
)

// Import is a single reference from a source file to a module, before it is
// resolved against the graph.
type Import struct {
	// Specifier is the module specifier exactly as written, e.g. "lodash/merge".
	Specifier string `json:"specifier"`
	// Package is the name of the package the specifier addresses ("lodash",
	// "@scope/pkg"). Empty for the project's own files and the standard library.
	Package string     `json:"package,omitempty"`
	Kind    ImportKind `json:"kind"`
	// Symbols are the imported names as exported by the module (not local aliases).
	// Empty for side-effect imports.
	Symbols []string `json:"symbols,omitempty"`
	// TypeOnly is true when the whole import is erased at runtime.
	TypeOnly bool `json:"typeOnly,omitempty"`
	// Line is the 1-based line of the reference.
	Line int `json:"line"`
}
