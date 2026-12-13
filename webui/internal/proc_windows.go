//go:build windows
// +build windows

package internal

import (
	"os/exec"
	"strconv"
)

func ConfigureCommand(cmd *exec.Cmd) {}

func TerminateProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
}

func ForceKillProcess(cmd *exec.Cmd) error {
	return TerminateProcess(cmd)
}
