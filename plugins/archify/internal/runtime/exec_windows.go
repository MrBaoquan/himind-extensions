//go:build windows

package runtime

import (
	"os/exec"
	"syscall"
)

// ConfigureCommand hides the console window for child processes.
func ConfigureCommand(command *exec.Cmd) {
	command.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
