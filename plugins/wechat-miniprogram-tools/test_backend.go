package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// The path identifies runtime configuration in the upload tree, not a source
// file or an environment label returned by a build script.
type testBackendProof struct {
	RuntimeArtifact string `json:"runtime_artifact"`
	ExpectedURL     string `json:"expected_url"`
	ProductionURL   string `json:"production_url"`
}

func checkTestBackend(in input, projectRoot, channel string) (string, error) {
	if in.TestBackend == nil {
		return "", nil
	}
	if in.Environment != "development" || in.UploadChannel != "ci" || channel != "ci" || in.AppID == "" {
		return "", errors.New("测试后端校验需要显式指定 development、CI 通道和 AppID")
	}
	return verifyTestBackend(projectRoot, *in.TestBackend)
}

func verifyTestBackend(projectRoot string, proof testBackendProof) (string, error) {
	expected, expectedErr := url.Parse(proof.ExpectedURL)
	production, productionErr := url.Parse(proof.ProductionURL)
	if expectedErr != nil || productionErr != nil || expected.Scheme != "https" || production.Scheme != "https" ||
		expected.Hostname() == "" || production.Hostname() == "" || expected.User != nil || production.User != nil ||
		expected.RawQuery != "" || production.RawQuery != "" || expected.Fragment != "" || production.Fragment != "" ||
		proof.ExpectedURL == proof.ProductionURL || strings.Contains(proof.ExpectedURL, proof.ProductionURL) {
		return "", errors.New("需要固定不同的测试和生产 HTTPS 地址")
	}
	name := filepath.FromSlash(proof.RuntimeArtifact)
	extension := strings.ToLower(filepath.Ext(name))
	if !filepath.IsLocal(name) || (extension != ".js" && extension != ".json") {
		return "", errors.New("测试后端校验需要上传目录内的运行时代码或配置文件")
	}
	root, err := filepath.EvalSymlinks(projectRoot)
	if err != nil {
		return "", err
	}
	resolved, err := filepath.EvalSymlinks(filepath.Join(root, name))
	if err != nil {
		return "", errors.New("上传产物缺少约定的后端配置文件")
	}
	path, err := ensureWithin(root, resolved)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", errors.New("约定的后端配置不是可读取的文件")
	}
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	const maxArtifact = 16 * 1024 * 1024
	data, err := io.ReadAll(io.LimitReader(file, maxArtifact+1))
	if err != nil || len(data) > maxArtifact {
		return "", errors.New("无法核对运行时后端配置")
	}
	if !bytes.Contains(data, []byte(proof.ExpectedURL)) || bytes.Contains(data, []byte(proof.ProductionURL)) {
		return "", errors.New("上传产物未通过测试后端核验")
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}
