//go:build !windows

package main

import "errors"

func openResultFile(string) error {
	return errors.New("当前平台暂不支持打开成果文件")
}
