package model

import (
	"context"
	"encoding/json"
	"errors"
)

// Errors a package registry reports.
var (
	ErrInvalidPackage = errors.New("invalid package name or version")
	ErrNotPublished   = errors.New("not found in the registry")
)

// Release is one version of a package as a registry describes it.
type Release struct {
	Version string
	// Repository names the source repository, as a JSON string or an object
	// with "url" and "directory" (the shape of package.json's "repository").
	Repository json.RawMessage
	// Download fetches the published files.
	Download func(ctx context.Context) (*Published, error)
}

// Published holds the texts of one published version that deplens reads.
type Published struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Files maps a path inside the package (without the archive's top
	// directory) to its text.
	Files map[string]string `json:"files"`
	// Truncated is true when some files were left out.
	Truncated bool `json:"truncated,omitempty"`
}
