package remoteapp

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

const pendingRemoteUpdate = "ai-npc.update.exe"

func stageRemoteUpdate(installed, state string, args []string) (bool, error) {
	if !strings.EqualFold(filepath.Base(installed), "ai-npc.exe") {
		return false, nil
	}
	if !regularFile(filepath.Join(filepath.Dir(installed), pendingRemoteUpdate)) {
		return false, nil
	}
	// The helper runs from its own file so Windows can replace the installed file.
	helper, err := os.CreateTemp(state, "ai-npc-updater-*.exe")
	if err != nil {
		return false, err
	}
	path := helper.Name()
	if err := copyUpdater(installed, helper); err != nil {
		_ = os.Remove(path)
		return false, err
	}
	updateArgs := append([]string{"remote-update", strconv.Itoa(os.Getpid()), installed}, args...)
	cmd := exec.Command(path, updateArgs...)
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
	if err := cmd.Start(); err != nil {
		_ = os.Remove(path)
		return false, err
	}
	_ = cmd.Process.Release()
	return true, nil
}

func copyUpdater(source string, destination *os.File) error {
	input, err := os.Open(source)
	if err != nil {
		return errors.Join(err, destination.Close())
	}
	defer input.Close()
	_, err = io.Copy(destination, input)
	return errors.Join(err, destination.Close())
}

// ApplyUpdate is the launcher helper entry point after the parent releases its executable.
func ApplyUpdate(args []string) error {
	if len(args) < 2 || !filepath.IsAbs(args[1]) || !strings.EqualFold(filepath.Base(args[1]), "ai-npc.exe") {
		return errors.New("Invalid AI-NPC update arguments")
	}
	pid, err := strconv.ParseUint(args[0], 10, 32)
	if err != nil || pid == 0 {
		return errors.New("Invalid AI-NPC launcher process ID")
	}
	installed := filepath.Clean(args[1])
	pending := filepath.Join(filepath.Dir(installed), pendingRemoteUpdate)
	options, err := parseRemote(append([]string(nil), args[2:]...))
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(options.state, "ai-npc-update.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	err = replaceRemoteExecutable(uint32(pid), installed, pending)
	if err != nil {
		fmt.Fprintln(log, err)
		return err
	}
	fmt.Fprintln(log, "Installed AI-NPC update")
	cmd := exec.Command(installed, append([]string{"remote"}, args[2:]...)...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	err = cmd.Run()
	if err != nil {
		fmt.Fprintln(log, err)
	}
	return err
}

func replaceRemoteExecutable(pid uint32, installed, pending string) error {
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, pid)
	if err == nil {
		defer windows.CloseHandle(process)
		status, err := windows.WaitForSingleObject(process, 10000)
		if err != nil {
			return err
		}
		if status != windows.WAIT_OBJECT_0 {
			return errors.New("Timed out waiting for the AI-NPC launcher to exit")
		}
	} else if !errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return err
	}
	if !regularFile(installed) || !regularFile(pending) {
		return errors.New("The installed or staged AI-NPC executable is missing")
	}
	if err := windows.MoveFileEx(windows.StringToUTF16Ptr(pending), windows.StringToUTF16Ptr(installed), windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return fmt.Errorf("apply AI-NPC update, ensure its old service has stopped: %w", err)
	}
	return nil
}
