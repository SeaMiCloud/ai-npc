package claudecode

import (
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
)

var extensionDir = regexp.MustCompile(`^anthropic\.claude-code-([0-9]+)\.([0-9]+)\.([0-9]+)-(win32-(?:x64|arm64))$`)

func resolveExtensionCLI(cmd string) string {
	if runtime.GOOS != "windows" || !filepath.IsAbs(cmd) {
		return cmd
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return cmd
	}
	resolved := replacementCLI(home, cmd)
	if resolved != cmd {
		slog.Info("claudecode: using updated editor extension", "extension", filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(resolved)))))
	}
	return resolved
}

// Only follow a missing, versioned native binary in the same editor and
// architecture. Respect existing pins, custom wrappers and permission errors.
func replacementCLI(home, cmd string) string {
	if _, err := os.Stat(cmd); !errors.Is(err, os.ErrNotExist) {
		return cmd
	}
	ext := filepath.Dir(filepath.Dir(filepath.Dir(cmd)))
	root := filepath.Dir(ext)
	binary := func(dir string) string { return filepath.Join(dir, "resources", "native-binary", "claude.exe") }
	if !strings.EqualFold(filepath.Clean(cmd), binary(ext)) {
		return cmd
	}
	if !strings.EqualFold(root, filepath.Join(home, ".cursor", "extensions")) && !strings.EqualFold(root, filepath.Join(home, ".vscode", "extensions")) {
		return cmd
	}
	original := extensionDir.FindStringSubmatch(filepath.Base(ext))
	if original == nil {
		return cmd
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		return cmd
	}
	var best []int
	selected := cmd
	for _, entry := range entries {
		if !entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		parts := extensionDir.FindStringSubmatch(entry.Name())
		if parts == nil || parts[4] != original[4] {
			continue
		}
		var version []int
		for _, part := range parts[1:4] {
			n, err := strconv.Atoi(part)
			if err != nil {
				break
			}
			version = append(version, n)
		}
		if len(version) != 3 || slices.Compare(version, best) <= 0 {
			continue
		}
		candidate := binary(filepath.Join(root, entry.Name()))
		real, err := filepath.EvalSymlinks(candidate)
		if err != nil || !strings.EqualFold(real, candidate) {
			continue
		}
		if _, err := exec.LookPath(candidate); err != nil {
			continue
		}
		selected, best = candidate, version
	}
	return selected
}
