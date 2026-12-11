// Package plugindata 解析插件的私有数据目录（沿用工作区既有约定）。
package plugindata

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Root 返回插件数据根目录（必要时创建）。
func Root() (string, error) {
	value := strings.TrimSpace(os.Getenv("HIMIND_PLUGIN_DATA_DIR"))
	if value == "" {
		if root := strings.TrimSpace(os.Getenv("HIMIND_PLUGIN_DATA_ROOT")); root != "" {
			value = filepath.Join(root, "data")
		}
	}
	if value == "" || !filepath.IsAbs(value) {
		return "", fmt.Errorf("Agent 未提供有效的拓展持久数据目录")
	}
	value = filepath.Clean(value)
	if err := os.MkdirAll(value, 0o755); err != nil {
		return "", fmt.Errorf("创建插件数据目录失败: %w", err)
	}
	return value, nil
}

// CacheRoot 返回 Agent 分配的可重建缓存目录（必要时创建）。
func CacheRoot() (string, error) {
	value := strings.TrimSpace(os.Getenv("HIMIND_PLUGIN_CACHE_DIR"))
	if value == "" {
		if root := strings.TrimSpace(os.Getenv("HIMIND_PLUGIN_DATA_ROOT")); root != "" {
			value = filepath.Join(root, "cache")
		}
	}
	if value == "" || !filepath.IsAbs(value) {
		return "", fmt.Errorf("Agent 未提供有效的拓展缓存目录")
	}
	value = filepath.Clean(value)
	if err := os.MkdirAll(value, 0o755); err != nil {
		return "", fmt.Errorf("创建拓展缓存目录失败: %w", err)
	}
	return value, nil
}

// Sub 返回数据根下的子目录（必要时创建）。
func Sub(name string) (string, error) {
	root, err := Root()
	if err != nil {
		return "", err
	}
	target := filepath.Join(root, name)
	if err := os.MkdirAll(target, 0o755); err != nil {
		return "", fmt.Errorf("创建目录失败 %s: %w", name, err)
	}
	return target, nil
}

// CacheSub 返回缓存根下的子目录（必要时创建）。
func CacheSub(name string) (string, error) {
	root, err := CacheRoot()
	if err != nil {
		return "", err
	}
	target := filepath.Join(root, name)
	if err := os.MkdirAll(target, 0o755); err != nil {
		return "", fmt.Errorf("创建缓存目录失败 %s: %w", name, err)
	}
	return target, nil
}
