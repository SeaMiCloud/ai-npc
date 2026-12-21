package cursor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// Cursor's Windows installer places the CLI and its Node runtime beside the
// public launchers. Use that runtime directly for the installed launchers.
func nativeCursorCommand(command string, args []string) (string, []string) {
	local := os.Getenv("LOCALAPPDATA")
	if local == "" {
		return command, args
	}
	root := filepath.Join(local, "cursor-agent")
	remaining := args
	matched := false
	if path, err := exec.LookPath(command); err == nil {
		for _, name := range []string{"agent.cmd", "cursor-agent.cmd"} {
			if strings.EqualFold(filepath.Clean(path), filepath.Join(root, name)) {
				matched = true
				break
			}
		}
	}
	if !matched && strings.EqualFold(filepath.Base(command), "powershell.exe") && len(args) >= 5 &&
		strings.EqualFold(args[0], "-NoProfile") && strings.EqualFold(args[1], "-ExecutionPolicy") &&
		strings.EqualFold(args[2], "Bypass") && strings.EqualFold(args[3], "-File") {
		for _, name := range []string{"agent.ps1", "cursor-agent.ps1"} {
			if strings.EqualFold(filepath.Clean(args[4]), filepath.Join(root, name)) {
				matched = true
				remaining = args[5:]
				break
			}
		}
	}
	if !matched {
		return command, args
	}
	runtime := newestCursorRuntime(root)
	if runtime == "" {
		return command, args
	}
	return filepath.Join(runtime, "node.exe"), append([]string{filepath.Join(runtime, "index.js")}, remaining...)
}

func newestCursorRuntime(root string) string {
	if hasCursorRuntime(root) {
		return root
	}
	versions := filepath.Join(root, "versions")
	entries, err := os.ReadDir(versions)
	if err != nil {
		return ""
	}
	var latest string
	var highest int
	for _, entry := range entries {
		date, _, _ := strings.Cut(entry.Name(), "-")
		parts := strings.Split(date, ".")
		if !entry.IsDir() || len(parts) != 3 {
			continue
		}
		year, e1 := strconv.Atoi(parts[0])
		month, e2 := strconv.Atoi(parts[1])
		day, e3 := strconv.Atoi(parts[2])
		version := year*10000 + month*100 + day
		dir := filepath.Join(versions, entry.Name())
		if e1 == nil && e2 == nil && e3 == nil && version >= highest && hasCursorRuntime(dir) {
			latest, highest = dir, version
		}
	}
	return latest
}

func hasCursorRuntime(dir string) bool {
	for _, name := range []string{"node.exe", "index.js"} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil || !st.Mode().IsRegular() {
			return false
		}
	}
	return true
}
