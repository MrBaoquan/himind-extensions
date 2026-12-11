// Package workspace resolves input paths and the workspace-relative project outputs.
//
// 为什么单独成包而不是散在各能力里：插件规范禁止越出工作区读写路径。如果每个能力各写一遍
// 拼接与校验，漏一个就是一次越界写入；集中之后，"越界"只有一处可能出错，也只需测一次。
package workspace

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Root 一个已解析的工作区根目录。
type Root struct {
	abs string
}

// Open 解析并校验工作区根目录。
func Open(raw string) (Root, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return Root{}, errors.New("workspace_root 不能为空")
	}
	abs, err := filepath.Abs(value)
	if err != nil {
		return Root{}, fmt.Errorf("workspace_root 无效: %w", err)
	}
	info, err := os.Stat(abs)
	if err != nil {
		return Root{}, fmt.Errorf("workspace_root 不存在: %w", err)
	}
	if !info.IsDir() {
		return Root{}, errors.New("workspace_root 不是目录")
	}
	return Root{abs: abs}, nil
}

// Abs 返回工作区根的绝对路径。
func (r Root) Abs() string { return r.abs }

// Resolve 把路径解析到工作区内。它用于输入文件和相对项目路径。
//
// 先 Resolve 再比较，而不是先拼字符串再判断前缀：`..`、符号链接、大小写差异
// 都会让朴素的前缀比较给出错误结论。
func (r Root) Resolve(relative string) (string, error) {
	value := strings.TrimSpace(relative)
	if value == "" {
		return "", errors.New("路径不能为空")
	}
	if filepath.IsAbs(value) {
		// 绝对路径也允许，但必须落在工作区内（调用方可能直接给绝对路径）。
		return r.EnsureInside(value)
	}
	return r.EnsureInside(filepath.Join(r.abs, value))
}

// ResolveOutput resolves relative outputs inside the workspace. An absolute
// output is an explicit destination and may be outside it.
func (r Root) ResolveOutput(raw string) (string, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return "", errors.New("输出路径不能为空")
	}
	if filepath.IsAbs(value) {
		return filepath.Abs(filepath.Clean(value))
	}
	return r.Resolve(value)
}

// EnsureInside 校验一个绝对路径确实位于工作区内。
func (r Root) EnsureInside(abs string) (string, error) {
	resolved, err := filepath.Abs(abs)
	if err != nil {
		return "", fmt.Errorf("路径无效: %w", err)
	}
	// 目标可能尚不存在（输出文件），所以比较"最近的已存在祖先"+"剩余部分"。
	existing := resolved
	var tail []string
	for {
		if _, statErr := os.Lstat(existing); statErr == nil {
			break
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			break
		}
		tail = append([]string{filepath.Base(existing)}, tail...)
		existing = parent
	}
	realExisting, err := filepath.EvalSymlinks(existing)
	if err != nil {
		realExisting = existing
	}
	final := realExisting
	if len(tail) > 0 {
		final = filepath.Join(append([]string{realExisting}, tail...)...)
	}
	root := r.abs
	if realRoot, err := filepath.EvalSymlinks(r.abs); err == nil {
		root = realRoot
	}
	if !isWithin(root, final) {
		return "", fmt.Errorf("路径越出工作区: %s", abs)
	}
	return resolved, nil
}

func isWithin(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	if rel == "." {
		return true
	}
	return !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && rel != ".."
}

// EnsureParentDir 创建输出文件的父目录（输出目录通常还不存在）。
func EnsureParentDir(path string) error {
	return os.MkdirAll(filepath.Dir(path), 0o755)
}
