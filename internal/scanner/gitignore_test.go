package scanner

import "testing"

func TestIgnoreMatch(t *testing.T) {
	r := parseIgnore("", []byte(`
# comment
*.log
!important.log
/build-out/
docs/**/*.tmp
**/fixtures
a?c
[Tt]emp
\#hash
`))
	tests := []struct {
		path  string
		dir   bool
		want  bool
		match bool
	}{
		{"x.log", false, true, true},
		{"deep/x.log", false, true, true},
		{"important.log", false, false, true},
		{"build-out", true, true, true},
		{"build-out", false, false, false}, // dir-only rule
		{"src/build-out", true, false, false},
		{"docs/a/b/c.tmp", false, true, true},
		{"docs/c.tmp", false, true, true},
		{"other/c.tmp", false, false, false},
		{"x/y/fixtures", true, true, true},
		{"abc", false, true, true},
		{"abbc", false, false, false},
		{"Temp", true, true, true},
		{"#hash", false, true, true},
		{"main.ts", false, false, false},
	}
	for _, tt := range tests {
		ign, ok := r.match(tt.path, tt.dir)
		if ign != tt.want || ok != tt.match {
			t.Errorf("match(%q, dir=%v) = %v,%v; want %v,%v", tt.path, tt.dir, ign, ok, tt.want, tt.match)
		}
	}
}

func TestIgnoreNestedFile(t *testing.T) {
	r := parseIgnore("pkg", []byte("/gen\n*.snap\n"))
	if ign, _ := r.match("pkg/gen", true); !ign {
		t.Error("pkg/gen should be ignored by pkg/.gitignore")
	}
	if ign, _ := r.match("gen", true); ign {
		t.Error("rules of pkg/.gitignore must not apply outside pkg")
	}
	if ign, _ := r.match("pkg/a/b.snap", false); !ign {
		t.Error("pkg/a/b.snap should be ignored")
	}
}
