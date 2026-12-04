package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
)

var mediaOperationIDPattern = regexp.MustCompile(`^(ingest|materialize|transfer|backup|verify|analysis)-[a-f0-9]{32}$`)

func lockMediaOperation(id string) (func(), error) {
	if !mediaOperationIDPattern.MatchString(id) {
		return nil, fmt.Errorf("操作编号无效")
	}
	root, err := pluginDataRoot()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, "asset-operation-locks")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, id+".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = tryLockMediaFile(f); err != nil {
		f.Close()
		return nil, fmt.Errorf("OPERATION_RUNNING: 操作正在另一个进程执行")
	}
	return func() { f.Close() }, nil
}

func startMediaIngestWorker(id string) error {
	if !mediaOperationIDPattern.MatchString(id) {
		return fmt.Errorf("入库编号无效")
	}
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	return launchMediaWorker(executable, "--ingest-worker", id)
}

func launchMediaWorker(executable, mode, id string) error {
	if !mediaOperationIDPattern.MatchString(id) {
		return fmt.Errorf("操作编号无效")
	}
	command := exec.Command(executable, mode, id)
	hideMediaWorker(command)
	command.Stdin = nil
	command.Stdout = nil
	command.Stderr = nil
	if err := command.Start(); err != nil {
		return err
	}
	return command.Process.Release()
}
