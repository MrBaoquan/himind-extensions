package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTestBackendProofUsesUploadArtifact(t *testing.T) {
	root := t.TempDir()
	proof := testBackendProof{
		RuntimeArtifact: "runtime.js",
		ExpectedURL:     "https://test.example.invalid/api",
		ProductionURL:   "https://production.example.invalid/api",
	}
	write := func(text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, proof.RuntimeArtifact), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("globalThis.backend = '" + proof.ExpectedURL + "';")
	if digest, err := verifyTestBackend(root, proof); err != nil || len(digest) != 64 {
		t.Fatalf("test artifact was rejected: %q %v", digest, err)
	}
	write("globalThis.backend = '" + proof.ProductionURL + "';")
	if _, err := verifyTestBackend(root, proof); err == nil {
		t.Fatal("production artifact passed the test backend gate")
	}
	write("const test = '" + proof.ExpectedURL + "'; globalThis.backend = '" + proof.ProductionURL + "';")
	if _, err := verifyTestBackend(root, proof); err == nil {
		t.Fatal("test marker masked production backend")
	}
	proof.RuntimeArtifact = "../runtime.js"
	if _, err := verifyTestBackend(root, proof); err == nil {
		t.Fatal("verification selected a file outside the upload tree")
	}
}
