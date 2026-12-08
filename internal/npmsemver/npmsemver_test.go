package npmsemver

import "testing"

func TestRelease(t *testing.T) {
	for in, want := range map[string]string{"1.2.3": "1.2.3", "1.2.3(react@18.0.0)": "1.2.3", "1.2.3_peer": "1.2.3", "2.0.0-rc.1": "2.0.0-rc.1", "link:../x": ""} {
		if got := (Scheme{}).Release(in); got != want {
			t.Errorf("Release(%q) = %q", in, got)
		}
	}
}
