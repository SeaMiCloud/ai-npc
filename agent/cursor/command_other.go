//go:build !windows

package cursor

func nativeCursorCommand(command string, args []string) (string, []string) {
	return command, args
}
