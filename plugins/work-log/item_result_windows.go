package main

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func openResultFile(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := windows.ShellExecute(0, nil, name, nil, nil, windows.SW_SHOWNORMAL); err != nil {
		return fmt.Errorf("无法用系统默认应用打开成果：%w", err)
	}
	return nil
}
