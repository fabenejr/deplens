package model

// Reference is one place in source code that imports a package or another
// workspace (layer 2 of docs/adr/0005-symbol-level-code-references.md).
type Reference struct {
	// File is relative to the repository root, with forward slashes.
	File string `json:"file"`
	Line int    `json:"line"`
	// Workspace is the node ID of the workspace that owns File.
	Workspace string `json:"workspace"`
	// Target is the node ID the import resolves to through the workspace's
	// declared dependencies. Empty when the package is not declared.
	Target string `json:"target,omitempty"`
	// ViaRoot is true when only the repository root declares the package.
	ViaRoot bool `json:"viaRoot,omitempty"`
	// Package is the package name as imported (an alias when one is used).
	Package   string `json:"package"`
	Specifier string `json:"specifier"`
	// Kind is how it is imported: esm, reexport, cjs or dynamic.
	Kind string `json:"kind"`
	// Symbols are the imported export names; "default" and "*" have their
	// usual meaning. Empty for side-effect imports.
	Symbols  []string `json:"symbols,omitempty"`
	TypeOnly bool     `json:"typeOnly,omitempty"`
}
