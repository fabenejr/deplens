package cli

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/fabenejr/deplens/internal/ecosystem"
	"github.com/fabenejr/deplens/internal/ecosystem/node"
	"github.com/fabenejr/deplens/internal/ecosystem/python"
	"github.com/fabenejr/deplens/internal/ecosystem/rust"
	"github.com/fabenejr/deplens/internal/model"
)

// ecosystems are the supported ones, in detection order; the first is the
// default when none is detected.
var ecosystems = []ecosystem.Ecosystem{node.Ecosystem{}, rust.Ecosystem{}, python.Ecosystem{}}

func ecosystemIDs() string {
	ids := make([]string, len(ecosystems))
	for i, e := range ecosystems {
		ids[i] = e.Info().ID
	}
	return strings.Join(ids, ", ")
}

func ecosystemFlag(fs *flag.FlagSet) *string {
	return fs.String("ecosystem", "", "ecosystem to read ("+ecosystemIDs()+"); detected from the lockfile when empty")
}

// selectEcosystem picks the ecosystem of this run. It reports a wrong id.
func selectEcosystem(dir, id string, stderr io.Writer) (ecosystem.Ecosystem, bool) {
	eco, detected, err := ecosystem.Select(dir, id, ecosystems...)
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return nil, false
	}
	if len(detected) > 1 {
		names := make([]string, len(detected))
		for i, e := range detected {
			names[i] = e.Info().ID
		}
		fmt.Fprintf(stderr, "deplens: found lockfiles of %s; reading %s (choose with -ecosystem)\n", strings.Join(names, ", "), eco.Info().ID)
	}
	return eco, true
}

func loadGraph(eco ecosystem.Ecosystem, dir string, stderr io.Writer) (*model.Graph, bool) {
	g, err := eco.Load(dir)
	if err != nil {
		fmt.Fprintf(stderr, "deplens: %v\n", err)
		return nil, false
	}
	return g, true
}

// unavailable reports a feature the ecosystem does not have.
func unavailable(stderr io.Writer, eco ecosystem.Ecosystem, feature string) int {
	fmt.Fprintf(stderr, "deplens: %s: not available for %s projects\n", feature, eco.Info().Name)
	return exitUsage
}

// splitSpec splits "name[@version]" as typed on the command line; a scoped
// name starts with "@".
func splitSpec(s string) (name, version string) {
	s, _, _ = strings.Cut(s, "(") // a peer suffix copied from the lockfile
	i := strings.LastIndex(s, "@")
	if i <= 0 {
		return s, ""
	}
	return s[:i], s[i+1:]
}
