package archify

import (
	"errors"
	"testing"
)

func TestRunFailureSurfacesTimeout(t *testing.T) {
	result := runFailure(RunResult{
		Err:      errors.New("Archify CLI timed out after 15m0s"),
		ExitCode: -1,
	}, errors.New("command produced no JSON output"))
	if result["timed_out"] != true {
		t.Fatalf("expected timed_out=true, got %#v", result)
	}
	if result["error"] != "Archify CLI timed out after 15m0s" {
		t.Fatalf("unexpected error: %#v", result["error"])
	}
	if result["parse_error"] != "command produced no JSON output" {
		t.Fatalf("unexpected parse_error: %#v", result["parse_error"])
	}
}
