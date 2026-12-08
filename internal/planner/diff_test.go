package planner

import (
	"strings"
	"testing"
)

func TestLineDiff(t *testing.T) {
	d := lineDiff("a\nb\nc\nd\ne\nf\ng\nh\ni\n", "a\nb\nc\nd\nE\nf\ng\nh\ni\n")
	var ops []string
	for _, l := range d {
		ops = append(ops, l.Op+l.Text)
	}
	want := "~1 unchanged line,=b,=c,=d,-e,+E,=f,=g,=h,~1 unchanged line"
	if got := strings.Join(ops, ","); got != want {
		t.Errorf("diff = %s", got)
	}
	if d := lineDiff("x\n", "x\n"); len(d) != 0 {
		t.Errorf("equal texts: %+v", d)
	}
	add, rem := countChanges(lineDiff("a\nb\n", "b\nc\n"))
	if add != 1 || rem != 1 {
		t.Errorf("+%d -%d", add, rem)
	}
}

func TestSlug(t *testing.T) {
	if got := slug(Op{Kind: OpReplace, Package: "@types/React", With: "valibot"}); got != "replace-types-react-valibot" {
		t.Errorf("slug = %s", got)
	}
}
