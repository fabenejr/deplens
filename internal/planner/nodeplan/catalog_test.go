package nodeplan

import (
	"testing"

	"go.yaml.in/yaml/v3"
)

const wsYAML = `packages:
  - apps/*
  - packages/*
catalog:
  react: 19.1.0
  react-dom: 19.1.0
`

func TestSetCatalog(t *testing.T) {
	tests := []struct {
		name, src, pkg, spec, want string
	}{
		{"update existing", wsYAML, "react", "^19.2.0", "packages:\n  - apps/*\n  - packages/*\ncatalog:\n  react: ^19.2.0\n  react-dom: 19.1.0\n"},
		{"sorted insert", wsYAML, "next", "15.3.0", "packages:\n  - apps/*\n  - packages/*\ncatalog:\n  next: 15.3.0\n  react: 19.1.0\n  react-dom: 19.1.0\n"},
		{"append at end", wsYAML, "zod", "3.24.1", wsYAML + "  zod: 3.24.1\n"},
		{"scoped name and range are quoted", wsYAML, "@types/react", ">=19", "packages:\n  - apps/*\n  - packages/*\ncatalog:\n  '@types/react': '>=19'\n  react: 19.1.0\n  react-dom: 19.1.0\n"},
		{"no catalog yet", "packages:\n  - apps/*\n", "zod", "^3.24.1", "packages:\n  - apps/*\n\ncatalog:\n  zod: ^3.24.1\n"},
		{"catalog followed by another key", "catalog:\n  # pinned\n  a: 1\nonlyBuiltDependencies:\n  - esbuild\n", "b", "2", "catalog:\n  # pinned\n  a: 1\n  b: 2\nonlyBuiltDependencies:\n  - esbuild\n"},
		{"crlf", "catalog:\r\n  a: 1\r\n", "a", "2", "catalog:\r\n  a: 2\r\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := &workspaceYAML{src: tt.src}
			w.setCatalog(tt.pkg, tt.spec)
			if w.src != tt.want {
				t.Errorf("got:\n%q\nwant:\n%q", w.src, tt.want)
			}
			var doc map[string]any
			if err := yaml.Unmarshal([]byte(w.src), &doc); err != nil {
				t.Errorf("invalid YAML: %v", err)
			}
			if got := w.catalog()[tt.pkg]; got != tt.spec {
				t.Errorf("catalog()[%s] = %q, want %q", tt.pkg, got, tt.spec)
			}
		})
	}
}
