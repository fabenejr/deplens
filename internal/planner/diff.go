package planner

import (
	"strconv"
	"strings"
)

// DiffLine is one line of a unified diff. Op is "=" (context), "+", "-" or
// "~" (skipped unchanged lines; Text says how many).
type DiffLine struct {
	Op   string `json:"op"`
	Text string `json:"text"`
	// Old and New are 1-based line numbers (0 when the line is not on that side).
	Old int `json:"old,omitempty"`
	New int `json:"new,omitempty"`
}

const (
	diffContext = 3
	// maxDiffCells bounds the LCS table; beyond it the changed middle is
	// shown as a block replacement.
	maxDiffCells = 4 << 20
)

// lineDiff compares two texts line by line and keeps diffContext lines of
// context around changes.
func lineDiff(before, after string) []DiffLine {
	a := splitLines(before)
	b := splitLines(after)

	// Common prefix and suffix are cheap and cover most manifest edits.
	pre := 0
	for pre < len(a) && pre < len(b) && a[pre] == b[pre] {
		pre++
	}
	suf := 0
	for suf < len(a)-pre && suf < len(b)-pre && a[len(a)-1-suf] == b[len(b)-1-suf] {
		suf++
	}
	var full []DiffLine
	for i := 0; i < pre; i++ {
		full = append(full, DiffLine{Op: "=", Text: a[i], Old: i + 1, New: i + 1})
	}
	full = append(full, middleDiff(a[pre:len(a)-suf], b[pre:len(b)-suf], pre, pre)...)
	for i := 0; i < suf; i++ {
		oi, ni := len(a)-suf+i, len(b)-suf+i
		full = append(full, DiffLine{Op: "=", Text: a[oi], Old: oi + 1, New: ni + 1})
	}
	return withContext(full)
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimSuffix(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// middleDiff is a classic LCS diff of the differing middle part.
func middleDiff(a, b []string, oldOff, newOff int) []DiffLine {
	var out []DiffLine
	if len(a)*len(b) > maxDiffCells {
		for i, l := range a {
			out = append(out, DiffLine{Op: "-", Text: l, Old: oldOff + i + 1})
		}
		for j, l := range b {
			out = append(out, DiffLine{Op: "+", Text: l, New: newOff + j + 1})
		}
		return out
	}
	// lcs[i][j] = LCS length of a[i:] and b[j:].
	lcs := make([][]int, len(a)+1)
	for i := range lcs {
		lcs[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			out = append(out, DiffLine{Op: "=", Text: a[i], Old: oldOff + i + 1, New: newOff + j + 1})
			i++
			j++
		case i < len(a) && (j == len(b) || lcs[i+1][j] >= lcs[i][j+1]):
			out = append(out, DiffLine{Op: "-", Text: a[i], Old: oldOff + i + 1})
			i++
		default:
			out = append(out, DiffLine{Op: "+", Text: b[j], New: newOff + j + 1})
			j++
		}
	}
	return out
}

// withContext drops unchanged lines far from any change.
func withContext(full []DiffLine) []DiffLine {
	keep := make([]bool, len(full))
	for i, l := range full {
		if l.Op == "=" {
			continue
		}
		for k := max(0, i-diffContext); k <= min(len(full)-1, i+diffContext); k++ {
			keep[k] = true
		}
	}
	var out []DiffLine
	skipped := 0
	flush := func() {
		if skipped > 0 {
			out = append(out, DiffLine{Op: "~", Text: plural(skipped, "unchanged line")})
			skipped = 0
		}
	}
	for i, l := range full {
		if !keep[i] {
			skipped++
			continue
		}
		flush()
		out = append(out, l)
	}
	if len(out) > 0 {
		flush()
	}
	return out
}

func plural(n int, what string) string {
	if n == 1 {
		return "1 " + what
	}
	return strconv.Itoa(n) + " " + what + "s"
}

// countChanges returns the added and removed line counts of a diff.
func countChanges(d []DiffLine) (added, removed int) {
	for _, l := range d {
		switch l.Op {
		case "+":
			added++
		case "-":
			removed++
		}
	}
	return added, removed
}
