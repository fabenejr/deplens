package cargosemver

import (
	"slices"
	"testing"
)

// The cases follow the semver crate, which is what Cargo uses.
func TestSatisfies(t *testing.T) {
	for _, tt := range []struct {
		rng     string
		in, out []string
	}{
		{"1.2", []string{"1.2.0", "1.9.3"}, []string{"1.1.9", "2.0.0"}},
		{"1.2.3", []string{"1.2.3", "1.3.0"}, []string{"1.2.2", "2.0.0"}},
		{"^1", []string{"1.0.0", "1.99.0"}, []string{"0.9.0", "2.0.0"}},
		{"0.2.3", []string{"0.2.3", "0.2.9"}, []string{"0.2.2", "0.3.0"}},
		{"0.2", []string{"0.2.0", "0.2.9"}, []string{"0.3.0"}},
		{"0.0.3", []string{"0.0.3"}, []string{"0.0.4", "0.1.0"}},
		{"0.0", []string{"0.0.9"}, []string{"0.1.0"}},
		{"0", []string{"0.9.0"}, []string{"1.0.0"}},
		{"~1.2.3", []string{"1.2.3", "1.2.9"}, []string{"1.2.2", "1.3.0"}},
		{"~1.2", []string{"1.2.0", "1.2.9"}, []string{"1.3.0"}},
		{"~1", []string{"1.9.0"}, []string{"2.0.0"}},
		{"=1.2", []string{"1.2.0", "1.2.9"}, []string{"1.3.0"}},
		{"=1.2.3", []string{"1.2.3", "1.2.3+build"}, []string{"1.2.4"}},
		{"1.*", []string{"1.0.0", "1.9.0"}, []string{"2.0.0"}},
		{"1.2.*", []string{"1.2.9"}, []string{"1.3.0"}},
		{"*", []string{"0.1.0", "9.0.0"}, []string{"1.0.0-alpha"}},
		{">1.2", []string{"1.3.0"}, []string{"1.2.9"}},
		{">=1.2, <1.5", []string{"1.2.0", "1.4.9"}, []string{"1.1.0", "1.5.0"}},
		{"<=1.2", []string{"1.2.9", "0.1.0"}, []string{"1.3.0"}},
		{"1.0.0-alpha.2", []string{"1.0.0-alpha.2", "1.0.0-alpha.10", "1.0.0"}, []string{"1.0.0-alpha.1", "1.1.0-alpha.2"}},
		{"1.0", nil, []string{"1.5.0-rc.1"}},
		// Unreadable requirements count as satisfied.
		{"nonsense", []string{"1.0.0"}, nil},
		{"", []string{"1.0.0"}, nil},
	} {
		for _, v := range tt.in {
			if !(Scheme{}).Satisfies(tt.rng, v) {
				t.Errorf("%q should match %s", tt.rng, v)
			}
		}
		for _, v := range tt.out {
			if (Scheme{}).Satisfies(tt.rng, v) {
				t.Errorf("%q should not match %s", tt.rng, v)
			}
		}
	}
}

func TestCompareAndRelease(t *testing.T) {
	got := []string{"1.10.0", "1.2.0", "0.11.1+wasi-0.2", "1.0.0", "1.0.0-rc.1", "0.11.1+wasi-0.1"}
	slices.SortFunc(got, Scheme{}.Compare)
	want := []string{"0.11.1+wasi-0.1", "0.11.1+wasi-0.2", "1.0.0-rc.1", "1.0.0", "1.2.0", "1.10.0"}
	if !slices.Equal(got, want) {
		t.Errorf("order = %v, want %v", got, want)
	}
	if v := (Scheme{}).Release("0.11.1+wasi-0.1"); v != "0.11.1+wasi-0.1" {
		t.Errorf("Release = %q", v)
	}
	if v := (Scheme{}).Release("^1"); v != "" {
		t.Errorf("Release of a requirement = %q", v)
	}
}
