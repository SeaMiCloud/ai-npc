package cursor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestNativeCursorCommandUsesCompleteInstalledRuntime(t *testing.T) {
	local := t.TempDir()
	t.Setenv("LOCALAPPDATA", local)
	root := filepath.Join(local, "cursor-agent")
	selected := filepath.Join(root, "versions", "2026.08.31-test")
	newer := filepath.Join(root, "versions", "2026.09.01-incomplete")
	for _, dir := range []string{selected, newer} {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{filepath.Join(selected, "node.exe"), filepath.Join(selected, "index.js"), filepath.Join(newer, "node.exe")} {
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(root, "agent.ps1"), "--example"}
	command, actual := nativeCursorCommand("powershell.exe", args)
	if command != filepath.Join(selected, "node.exe") || !slices.Equal(actual, []string{filepath.Join(selected, "index.js"), "--example"}) {
		t.Fatalf("unexpected runtime: %s %v", command, actual)
	}
	args[4] = filepath.Join(local, "custom.ps1")
	command, actual = nativeCursorCommand("powershell.exe", args)
	if command != "powershell.exe" || !slices.Equal(actual, args) {
		t.Fatalf("custom command changed: %s %v", command, actual)
	}
}
