package pypi

import (
	"slices"
	"testing"
)

func TestCompareOrdersAsPEP440(t *testing.T) {
	// Each is older than the next.
	want := []string{
		"1.0.dev1", "1.0a1.dev1", "1.0a1", "1.0b2", "1.0rc1", "1.0rc1.post1",
		"1.0", "1.0+abc", "1.0+1", "1.0.post1.dev1", "1.0.post1", "1.0.1",
		"1.9", "1.10", "2024.1.1", "1!0.1", "local",
	}
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortFunc(got, Scheme{}.Compare)
	if !slices.Equal(got, want) {
		t.Errorf("order = %q", got)
	}
	for _, same := range [][2]string{{"1.0", "1.0.0"}, {"1.0alpha1", "1.0a1"}, {"v1.0-1", "1.0.post1"}, {"1.0RC1", "1.0c1"}} {
		if (Scheme{}).Compare(same[0], same[1]) != 0 {
			t.Errorf("%q and %q are one version", same[0], same[1])
		}
	}
}

// The expected results agree with the "packaging" library.
func TestSatisfies(t *testing.T) {
	for _, tt := range []struct {
		rng, version string
		want         bool
	}{
		{">=1.4,<2", "1.9.3", true},
		{">=1.4,<2", "2.0", false},
		{"<2.0", "2.0rc1", false},
		{"<2.0rc2", "2.0rc1", true},
		{"<1.0.post1", "1.0rc1", true},
		{">1.0", "1.0.post1", false},
		{">1.0", "1.0+cpu", false},
		{">1.0a1", "1.0.post1", true},
		{">1.0", "1.0.1", true},
		{"<=1.0", "1.0+cpu", true},
		{"==1.0", "1.0+cpu", true},
		{"==1.0+cpu", "1.0", false},
		{"==1.4.*", "1.4.5", true},
		{"==1.4.*", "1.5", false},
		{"!=1.4.*", "1.4.5", false},
		{"~=2.2", "2.9", true},
		{"~=2.2", "3.0", false},
		{"~=1.4.5", "1.4.9", true},
		{"~=1.4.5", "1.5", false},
		{"===1.0", "1.0.0", false},
		{"", "1.0", true},
		// Not readable: no problem is claimed.
		{"^1.0", "2.0", true},
		{"~=1", "2.0", true},
		{">=1.0", "local", true},
	} {
		if got := (Scheme{}).Satisfies(tt.rng, tt.version); got != tt.want {
			t.Errorf("Satisfies(%q, %q) = %v", tt.rng, tt.version, got)
		}
	}
}

func TestRelease(t *testing.T) {
	if (Scheme{}).Release("2.4.0+cpu") != "2.4.0+cpu" || (Scheme{}).Release("local") != "" {
		t.Error("Release keeps versions only")
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]string{"PyYAML": "pyyaml", "Typing_Extensions": "typing-extensions", "zope.interface": "zope-interface", "a__.-b": "a-b"} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q", in, got)
		}
		if !ValidName(in) {
			t.Errorf("%q is a name", in)
		}
	}
	for _, bad := range []string{"", "-rf", "--index-url=x", "a b", "a/b", "x@1", "ab-"} {
		if ValidName(bad) {
			t.Errorf("%q is not a name", bad)
		}
	}
}
