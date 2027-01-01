package claudecode

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReplacementCLI_AfterEditorUpgrade(t *testing.T) {
	home := t.TempDir()
	makePath := func(editor, version string) string {
		return filepath.Join(home, editor, "extensions", "anthropic.claude-code-"+version, "resources", "native-binary", "claude.exe")
	}
	install := func(p string) {
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("test fixture"), 0700); err != nil {
			t.Fatal(err)
		}
	}
	old := makePath(".cursor", "2.1.8-win32-x64")
	latest := makePath(".cursor", "2.1.10-win32-x64")
	for _, v := range []string{"2.1.9-win32-x64", "2.1.10-win32-x64", "2.1.11-win32-arm64", "3.0.0-dev-win32-x64"} {
		install(makePath(".cursor", v))
	}
	install(makePath(".vscode", "4.0.0-win32-x64"))
	if got := replacementCLI(home, old); got != latest {
		t.Fatalf("got %q want %q", got, latest)
	}
	if err := os.Remove(latest); err != nil {
		t.Fatal(err)
	}
	if got := replacementCLI(home, old); got != makePath(".cursor", "2.1.9-win32-x64") {
		t.Fatalf("incomplete installation selected: %q", got)
	}
	install(old)
	for _, cmd := range []string{old, "claude", makePath("custom", "2.1.8-win32-x64"), filepath.Join(home, "missing.exe")} {
		if got := replacementCLI(home, cmd); got != cmd {
			t.Fatalf("changed explicit command %q to %q", cmd, got)
		}
	}
}
