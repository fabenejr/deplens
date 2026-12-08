package apidiff

import (
	"regexp"
	"sort"
	"unicode/utf8"
)

// Change kinds.
const (
	Removed = "removed"
	Changed = "changed"
	Added   = "added"
)

// Change is one export that differs between the versions.
type Change struct {
	// ID is a short handle the AI must cite ("D1"); set by the caller.
	ID     string `json:"id,omitempty"`
	Symbol string `json:"symbol"`
	Kind   string `json:"kind"`
	Change string `json:"change"`
	Before string `json:"before,omitempty"`
	After  string `json:"after,omitempty"`
	// Member-level differences of classes, interfaces, enums and namespaces.
	RemovedMembers []string `json:"removedMembers,omitempty"`
	AddedMembers   []string `json:"addedMembers,omitempty"`
	ChangedMembers []string `json:"changedMembers,omitempty"`
	// Via is the used symbol whose declaration mentions this one, when the
	// code does not import it directly.
	Via string `json:"via,omitempty"`
}

// Diff is the comparison of two APIs, filtered to what the code uses.
type Diff struct {
	BeforeEntry string `json:"beforeEntry,omitempty"`
	AfterEntry  string `json:"afterEntry,omitempty"`
	// Unsupported says why no comparison was made.
	Unsupported string `json:"unsupported,omitempty"`
	Partial     bool   `json:"partial,omitempty"`
	// AllSymbols is true when every export was kept: the code was not
	// scanned, or it imports the whole module ("*").
	AllSymbols bool `json:"allSymbols"`
	// Used are the imported symbols the comparison was filtered with.
	Used []string `json:"used,omitempty"`
	// Changes are removed and changed exports the code may depend on.
	Changes []Change `json:"changes"`
	// Totals over the whole API, before filtering.
	Removed int `json:"removed"`
	Changed int `json:"changed"`
	Added   int `json:"added"`
	// Omitted counts relevant changes left out by the size cap.
	Omitted int `json:"omitted,omitempty"`
}

// Caps on what a Diff carries.
const (
	maxChanges = 60
	maxMembers = 30
	maxSig     = 600
	maxVia     = 200
)

var identRE = regexp.MustCompile(`[A-Za-z_$][A-Za-z0-9_$]*`)

// Compare diffs two APIs. used are the export names the code imports; nil
// (code not scanned) or a "*" import keeps every change. Exports that the
// declarations of used symbols mention are kept too, so a changed options
// interface shows up when only the function taking it is imported.
func Compare(before, after *API, used []string) Diff {
	d := Diff{BeforeEntry: before.Entry, AfterEntry: after.Entry, Partial: before.Partial || after.Partial, Changes: []Change{}}
	switch {
	case before.Unsupported != "":
		d.Unsupported = before.Unsupported
		return d
	case after.Unsupported != "":
		d.Unsupported = after.Unsupported
		return d
	}

	all := used == nil
	for _, u := range used {
		if u == "*" {
			all = true
		}
	}
	d.AllSymbols = all
	if !all {
		d.Used = append([]string(nil), used...)
		sort.Strings(d.Used)
	}
	relevant := map[string]string{} // name -> via ("" for direct use)
	if !all {
		for _, u := range used {
			relevant[u] = ""
		}
		expand(relevant, before, after)
	}

	var changes []Change
	for _, name := range sortedKeys(before.Symbols) {
		b := before.Symbols[name]
		a, ok := after.Symbols[name]
		var c Change
		switch {
		case !ok:
			d.Removed++
			c = Change{Symbol: name, Kind: b.Kind, Change: Removed, Before: clip(b.Sig)}
		case b.Kind != a.Kind || b.Sig != a.Sig || !sameMembers(b.Members, a.Members):
			d.Changed++
			c = Change{Symbol: name, Kind: a.Kind, Change: Changed, Before: clip(b.Sig), After: clip(a.Sig)}
			if c.Before == c.After {
				c.After = ""
			}
			bm, am := b.Members, a.Members
			if a.Kind == KindNamespace {
				bm, am = labelRenamed(bm, am)
			}
			c.RemovedMembers, c.AddedMembers, c.ChangedMembers = memberDiff(bm, am)
		default:
			continue
		}
		via, ok := relevant[name]
		if !all && !ok {
			continue
		}
		c.Via = via
		changes = append(changes, c)
	}
	for name := range after.Symbols {
		if _, ok := before.Symbols[name]; !ok {
			d.Added++
		}
	}
	// Direct uses first, removals before changes.
	sort.SliceStable(changes, func(i, j int) bool {
		if (changes[i].Via == "") != (changes[j].Via == "") {
			return changes[i].Via == ""
		}
		return changes[i].Change == Removed && changes[j].Change != Removed
	})
	if len(changes) > maxChanges {
		d.Omitted = len(changes) - maxChanges
		changes = changes[:maxChanges]
	}
	d.Changes = append(d.Changes, changes...)
	return d
}

// expand adds the exports mentioned by the declarations of relevant ones,
// transitively, remembering which used symbol led to each.
func expand(relevant map[string]string, apis ...*API) {
	queue := sortedKeys(relevant)
	for len(queue) > 0 && len(relevant) < maxVia {
		name := queue[0]
		queue = queue[1:]
		root := relevant[name]
		if root == "" {
			root = name
		}
		for _, api := range apis {
			s, ok := api.Symbols[name]
			if !ok {
				continue
			}
			for _, id := range identRE.FindAllString(s.Sig+" "+membersText(s), -1) {
				if _, seen := relevant[id]; seen {
					continue
				}
				if _, exported := apis[0].Symbols[id]; !exported {
					continue
				}
				relevant[id] = root
				queue = append(queue, id)
			}
		}
	}
}

func sameMembers(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if w, ok := b[k]; !ok || w != v {
			return false
		}
	}
	return true
}

func memberDiff(before, after map[string]string) (removed, added, changed []string) {
	for _, k := range sortedKeys(before) {
		if v, ok := after[k]; !ok {
			removed = append(removed, clip(before[k]))
		} else if v != before[k] {
			changed = append(changed, clip(before[k])+" → "+clip(v))
		}
	}
	for _, k := range sortedKeys(after) {
		if _, ok := before[k]; !ok {
			added = append(added, clip(after[k]))
		}
	}
	return capList(removed), capList(added), capList(changed)
}

// declaredRE matches the name a declaration gives itself.
var declaredRE = regexp.MustCompile(`^(?:abstract class|class|interface|type|enum|namespace|function|const|let|var)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)

// labelRenamed prefixes namespace members exported under a name other than
// the declared one (`export { ZodType as Schema }`) with the exported name,
// so a change to Schema does not read as a change to ZodType. A member is
// labelled on both sides or neither, and equal members stay equal.
func labelRenamed(before, after map[string]string) (map[string]string, map[string]string) {
	renamed := map[string]bool{}
	for _, m := range []map[string]string{before, after} {
		for k, v := range m {
			if d := declaredRE.FindStringSubmatch(v); d != nil && d[1] != k {
				renamed[k] = true
			}
		}
	}
	label := func(m map[string]string) map[string]string {
		out := make(map[string]string, len(m))
		for k, v := range m {
			if renamed[k] {
				v = k + ": " + v
			}
			out[k] = v
		}
		return out
	}
	return label(before), label(after)
}

func capList(s []string) []string {
	if len(s) > maxMembers {
		return append(s[:maxMembers:maxMembers], "…and more")
	}
	return s
}

func clip(s string) string {
	if len(s) <= maxSig {
		return s
	}
	s = s[:maxSig]
	for !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	return s + "…"
}
