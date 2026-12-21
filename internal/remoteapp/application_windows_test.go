package remoteapp

import (
	"context"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestConnectedTCPRowsRequiresMatchingEstablishedDesktop(t *testing.T) {
	table := make([]byte, 28)
	binary.LittleEndian.PutUint32(table[:4], 1)
	row := table[4:]
	binary.LittleEndian.PutUint32(row[:4], 5)
	copy(row[12:16], []byte{127, 0, 0, 1})
	binary.BigEndian.PutUint16(row[16:18], 27691)
	binary.LittleEndian.PutUint32(row[20:24], 42)
	pids := map[uint32]bool{42: true}
	if !connectedTCPRows(table, pids, 27691) {
		t.Fatal("did not match the desktop connection")
	}
	if connectedTCPRows(table, pids, 27692) || connectedTCPRows(table, map[uint32]bool{1: true}, 27691) || connectedTCPRows(table[:27], pids, 27691) {
		t.Fatal("matched an unrelated or truncated connection")
	}
	row[0] = 2
	if connectedTCPRows(table, pids, 27691) {
		t.Fatal("matched a connection that is not established")
	}
}

func TestRemoteConsoleHandoff(t *testing.T) {
	const childFlag = "AI_CONNECT_TEST_CONSOLE_HANDOFF"
	if os.Getenv(childFlag) != "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRemoteConsoleHandoff$")
		cmd.Env = append(os.Environ(), childFlag+"=1")
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE, HideWindow: true}
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("isolated console: %v\n%s", err, output)
		}
		return
	}
	var pids [3]uint32
	console := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetConsoleProcessList")
	if count, _, _ := console.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids))); count != 1 {
		t.Fatalf("expected an isolated console, got %d attached processes", count)
	}
	keepRemoteConsole(t.TempDir(), "http://127.0.0.1:59900", "fixture-token")
	system, err := windows.GetSystemDirectory()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		count, _, _ := console.Call(uintptr(unsafe.Pointer(&pids[0])), uintptr(len(pids)))
		if count == 2 {
			for _, pid := range pids[:count] {
				if pid == uint32(os.Getpid()) || !strings.EqualFold(processPath(pid), filepath.Join(system, "cmd.exe")) {
					continue
				}
				process, err := os.FindProcess(int(pid))
				if err != nil {
					t.Fatal(err)
				}
				defer process.Release()
				if err := process.Kill(); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("the interactive CMD did not attach to the launcher console")
}

func TestRemoteOptionsLegacyLauncherFlags(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "AI Connect")
	options, err := parseRemote([]string{"-SharedDesktop", "-StateDirectory=" + dir, "-NoBrowser", "-WebPort", "59900"})
	if err != nil {
		t.Fatal(err)
	}
	if !options.shared || !options.noBrowser || options.state != dir || options.port != 59900 {
		t.Fatalf("unexpected launcher options: %+v", options)
	}
}
