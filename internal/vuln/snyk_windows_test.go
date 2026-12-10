package vuln

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A project must not be able to stand in for the node that a .cmd shim calls.
func TestExecRunnerIgnoresProgramsInTheProject(t *testing.T) {
	bin, project := t.TempDir(), t.TempDir()
	shim := filepath.Join(bin, "snyk.cmd")
	for path, text := range map[string]string{
		shim: "@deplens-test-node\r\n",
		filepath.Join(project, "deplens-test-node.bat"): "@echo HIJACKED\r\n",
	} {
		if err := os.WriteFile(path, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// Some shells set it already; the runner must not depend on that.
	t.Setenv("NoDefaultCurrentDirectoryInExePath", "")
	_ = os.Unsetenv("NoDefaultCurrentDirectoryInExePath")
	out, _, err := execRunner(context.Background(), project, shim)
	if err != nil || strings.Contains(string(out), "HIJACKED") {
		t.Fatalf("output %q, %v", out, err)
	}
}
