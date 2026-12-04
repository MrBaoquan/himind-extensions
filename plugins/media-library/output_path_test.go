package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAcquisitionOutputCanonicalParentsPreserveExactTarget(t *testing.T) {
	root := t.TempDir()
	canonical, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	// An in-progress receipt is valid before its output has been created.
	if !sameAcquisitionOutput(filepath.Join(root, "audio.wav"), filepath.Join(canonical, "audio.wav")) {
		t.Fatal("equivalent canonical parent rejected")
	}
	if sameAcquisitionOutput(filepath.Join(root, "other.wav"), filepath.Join(canonical, "audio.wav")) || sameAcquisitionOutput("audio.wav", filepath.Join(root, "audio.wav")) {
		t.Fatal("different target or relative receipt accepted")
	}
	outside := filepath.Join(t.TempDir(), "audio.wav")
	if err = os.WriteFile(outside, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if sameAcquisitionOutput(outside, filepath.Join(root, "audio.wav")) {
		t.Fatal("outside receipt accepted")
	}
}
