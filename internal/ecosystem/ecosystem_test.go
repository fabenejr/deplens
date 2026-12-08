package ecosystem_test

import (
	"errors"
	"testing"

	"github.com/fabenejr/deplens/internal/ecosystem"
	"github.com/fabenejr/deplens/internal/ecosystem/node"
	"github.com/fabenejr/deplens/internal/ecosystem/python"
	"github.com/fabenejr/deplens/internal/ecosystem/rust"
)

// all is every ecosystem; a new one belongs here and in package cli.
var all = []ecosystem.Ecosystem{node.Ecosystem{}, rust.Ecosystem{}, python.Ecosystem{}}

func TestCapabilitiesMatchParts(t *testing.T) {
	for _, e := range all {
		id := e.Info().ID
		c := e.Capabilities("")
		if c.Code != (e.Code() != nil) {
			t.Errorf("%s: Capabilities.Code = %v, Code() disagrees", id, c.Code)
		}
		if c.Plan != (e.Planner() != nil) || c.Plan != (len(c.Operations) > 0) {
			t.Errorf("%s: Capabilities.Plan = %v, Planner() or Operations disagree", id, c.Plan)
		}
		src := e.Sources(t.TempDir(), nil, "")
		if c.Explain != (src != nil) {
			t.Errorf("%s: Capabilities.Explain = %v, Sources() disagrees", id, c.Explain)
		}
		if src != nil && (c.APIDiff != (src.API != nil) || src.Versions == nil || src.Registry == nil) {
			t.Errorf("%s: incomplete sources: %+v", id, src)
		}
		if e.ValidName("-rf") || e.ValidName("") {
			t.Errorf("%s: names a command line reads as a flag must be refused", id)
		}
	}
}

func TestSelect(t *testing.T) {
	const pnpm = "../lockfile/pnpm/testdata/workspace"
	for _, tt := range []struct {
		name, root, id string
		detected       int
	}{
		{"detected", pnpm, "", 1},
		{"named", t.TempDir(), "node", 0},
		{"nothing detected", t.TempDir(), "", 0},
	} {
		e, detected, err := ecosystem.Select(tt.root, tt.id, all...)
		if err != nil || e.Info().ID != "node" || len(detected) != tt.detected {
			t.Errorf("%s: %v %d %v", tt.name, e, len(detected), err)
		}
	}
	const cargo = "../lockfile/cargo/testdata/workspace"
	if e, _, err := ecosystem.Select(cargo, "", all...); err != nil || e.Info().ID != "rust" {
		t.Errorf("cargo: %v %v", e, err)
	}
	if _, _, err := ecosystem.Select(pnpm, "cobol", all...); !errors.Is(err, ecosystem.ErrUnknown) {
		t.Errorf("unknown: %v", err)
	}
}

func TestNodeCatalogIsPnpmOnly(t *testing.T) {
	n := node.Ecosystem{}
	if len(n.Capabilities("pnpm").Operations) != len(n.Capabilities("npm").Operations)+1 {
		t.Error("only pnpm has a catalog")
	}
}
