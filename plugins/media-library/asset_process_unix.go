//go:build !windows

package main

import (
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
)

func tryLockMediaFile(f *os.File) error { return unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
func hideMediaWorker(c *exec.Cmd)       {}
