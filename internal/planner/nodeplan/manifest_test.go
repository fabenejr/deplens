package nodeplan

import (
	"encoding/json"
	"strings"
	"testing"
)

const pkgJSON = `{
  "name": "@fixture/web",
  "scripts": { "build": "next build" },
  "dependencies": {
    "next": "15.3.0",
    "react": "catalog:",
    "zod": "3.23.8"
  },
  "devDependencies": {
    "@testing-library/react-hooks": "8.0.1"
  },
  "peerDependencies": {}
}
`

func TestManifestSet(t *testing.T) {
	m := &manifest{src: []byte(pkgJSON)}
	ok, err := m.set(SectionProd, "zod", "^3.24.1")
	if err != nil || !ok {
		t.Fatalf("set: %v %v", ok, err)
	}
	want := strings.Replace(pkgJSON, `"zod": "3.23.8"`, `"zod": "^3.24.1"`, 1)
	if string(m.src) != want {
		t.Errorf("got:\n%s", m.src)
	}
	if ok, _ := m.set(SectionDev, "zod", "1"); ok {
		t.Error("set in a section without the dependency must report false")
	}
}

func TestManifestRemove(t *testing.T) {
	tests := []struct{ section, name, want string }{
		{SectionProd, "react", strings.Replace(pkgJSON, "    \"react\": \"catalog:\",\n", "", 1)},
		{SectionProd, "zod", strings.Replace(pkgJSON, ",\n    \"zod\": \"3.23.8\"", "", 1)},
		{SectionProd, "next", strings.Replace(pkgJSON, "    \"next\": \"15.3.0\",\n", "", 1)},
		{SectionDev, "@testing-library/react-hooks", strings.Replace(pkgJSON, "\n    \"@testing-library/react-hooks\": \"8.0.1\"\n  ", "", 1)},
	}
	for _, tt := range tests {
		m := &manifest{src: []byte(pkgJSON)}
		if ok, err := m.remove(tt.section, tt.name); err != nil || !ok {
			t.Fatalf("remove %s: %v %v", tt.name, ok, err)
		}
		if string(m.src) != tt.want {
			t.Errorf("remove %s:\n%s", tt.name, m.src)
		}
		var v any
		if json.Unmarshal(m.src, &v) != nil {
			t.Errorf("remove %s produced invalid JSON", tt.name)
		}
	}
}

func TestManifestAdd(t *testing.T) {
	m := &manifest{src: []byte(pkgJSON)}
	if err := m.add(SectionProd, "valibot", "^1.0.0"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(m.src), "\"react\": \"catalog:\",\n    \"valibot\": \"^1.0.0\",\n    \"zod\"") {
		t.Errorf("sorted insert:\n%s", m.src)
	}
	if err := m.add(SectionProd, "zzz", "1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(m.src), "\"zod\": \"3.23.8\",\n    \"zzz\": \"1\"\n  }") {
		t.Errorf("append at end:\n%s", m.src)
	}
	if err := m.add(SectionPeer, "react", "^19"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(m.src), "\"peerDependencies\": {\n    \"react\": \"^19\"\n  }") {
		t.Errorf("empty section:\n%s", m.src)
	}
	if err := m.add(SectionOptional, "fsevents", "2.3.3"); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(m.src), "},\n  \"optionalDependencies\": {\n    \"fsevents\": \"2.3.3\"\n  }\n}\n") {
		t.Errorf("new section:\n%s", m.src)
	}
	var v map[string]any
	if err := json.Unmarshal(m.src, &v); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, m.src)
	}
}

func TestManifestKeepsCRLFAndTabs(t *testing.T) {
	src := "{\r\n\t\"dependencies\": {\r\n\t\t\"a\": \"1\"\r\n\t}\r\n}\r\n"
	m := &manifest{src: []byte(src)}
	if err := m.add(SectionProd, "b", "2"); err != nil {
		t.Fatal(err)
	}
	want := "{\r\n\t\"dependencies\": {\r\n\t\t\"a\": \"1\",\r\n\t\t\"b\": \"2\"\r\n\t}\r\n}\r\n"
	if string(m.src) != want {
		t.Errorf("got %q", m.src)
	}
}

func TestManifestDeps(t *testing.T) {
	m := &manifest{src: []byte(pkgJSON)}
	got, err := m.deps("react", allSections)
	if err != nil || len(got) != 1 || got[SectionProd] != "catalog:" {
		t.Errorf("deps = %v, %v", got, err)
	}
	if _, err := (&manifest{src: []byte(`{"a": }`)}).deps("x", allSections); err == nil {
		t.Error("invalid JSON must fail")
	}
}

func TestQuoteDoesNotEscapeHTML(t *testing.T) {
	if got := string(quote(">=1 <2")); got != `">=1 <2"` {
		t.Errorf("quote = %s", got)
	}
}
