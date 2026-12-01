//go:build !windows

package runtime

import "os/exec"

// ConfigureCommand is a no-op outside Windows.
func ConfigureCommand(command *exec.Cmd) {}
