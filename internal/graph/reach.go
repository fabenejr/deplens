package graph

import (
	"strings"

	"github.com/fabenejr/deplens/internal/model"
)

// Reachable lists the nodes that installing the workspace brings in, not
// including itself. Dependencies of an extra count only when asked for,
// except the workspace's own extras.
func Reachable(g *model.Graph, workspace string) []string {
	// asked collects the extras requested from each node reached so far.
	asked := map[string]string{}
	var reached []string
	queue := []string{workspace}
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, e := range g.Out(id) {
			if e.To == workspace || (id != workspace && !e.EnabledBy(asked[id])) {
				continue
			}
			requests, seen := asked[e.To]
			grown := false
			for _, r := range strings.Split(e.Requests, ",") {
				if r != "" && !strings.Contains(","+requests+",", ","+r+",") {
					requests = strings.TrimPrefix(requests+","+r, ",")
					grown = true
				}
			}
			asked[e.To] = requests
			if !seen {
				reached = append(reached, e.To)
			}
			// Look again at a node that was asked for something more.
			if !seen || grown {
				queue = append(queue, e.To)
			}
		}
	}
	return reached
}
