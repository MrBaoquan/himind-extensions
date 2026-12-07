package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func resultFile(path string) (string, error) {
	path = strings.TrimSpace(path)
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "\r\n\x00") {
		return "", errors.New("请选择本机成果文件或输入完整路径")
	}
	path = filepath.Clean(path)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("找不到成果文件，请核对路径")
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".docx", ".pptx", ".xlsx", ".pdf", ".mp4", ".mov", ".webm", ".jpg", ".jpeg", ".png", ".txt", ".md", ".zip":
		return path, nil
	default:
		return "", errors.New("此文件格式暂不支持关联")
	}
}

func saveWorkItemReferences(in input) (any, error) {
	root, err := logRoot(in.LogRoot)
	if err != nil {
		return nil, err
	}
	unlock, err := lockRoot(root)
	if err != nil {
		return nil, err
	}
	defer unlock()
	file, err := readWorkItems(root)
	if err != nil {
		return nil, err
	}
	for i := range file.Items {
		item := &file.Items[i]
		if item.ID != in.WorkItemID {
			continue
		}
		switch {
		case in.ResultPath != "":
			path, err := resultFile(in.ResultPath)
			if err != nil {
				return nil, err
			}
			if slices.ContainsFunc(item.ResultPaths, func(value string) bool { return strings.EqualFold(value, path) }) {
				return *item, nil
			}
			if len(item.ResultPaths) >= 30 {
				return nil, errors.New("一个工作项最多关联 30 个成果文件")
			}
			item.ResultPaths = append(item.ResultPaths, path)
		case in.RemovePath != "":
			item.ResultPaths = slices.DeleteFunc(item.ResultPaths, func(path string) bool { return path == in.RemovePath })
		default:
			return nil, errors.New("请选择要关联的成果文件")
		}
		return *item, writeWorkItems(root, file)
	}
	return nil, errors.New("未找到工作项")
}

func openWorkItemResult(in input) (any, error) {
	root, err := logRoot(in.LogRoot)
	if err != nil {
		return nil, err
	}
	file, err := readWorkItems(root)
	if err != nil {
		return nil, err
	}
	for _, item := range file.Items {
		if item.ID == in.WorkItemID && slices.Contains(item.ResultPaths, in.ResultPath) {
			path, err := resultFile(in.ResultPath)
			if err != nil {
				return nil, err
			}
			if err := openResultFile(path); err != nil {
				return nil, err
			}
			return map[string]any{"opened": true}, nil
		}
	}
	return nil, errors.New("此文件未关联到当前工作项")
}
