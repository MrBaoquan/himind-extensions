package archify

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"himind-plugin/archify/internal/runtime"
)

// Runner executes the pinned Archify CLI through Node.
type Runner struct {
	NodePath      string
	ScriptPath    string
	WorkspaceRoot string
	BrowserPath   string
}

// RunResult is one CLI invocation.
type RunResult struct {
	Stdout   string
	Stderr   string
	ExitCode int
	Err      error
	Duration time.Duration
}

// Run invokes node <script> with an argument array. It never uses a shell.
func (r Runner) Run(timeout time.Duration, args ...string) RunResult {
	started := time.Now()
	if strings.TrimSpace(r.NodePath) == "" {
		return RunResult{ExitCode: -1, Err: errors.New("Node.js is not available")}
	}
	if strings.TrimSpace(r.ScriptPath) == "" {
		return RunResult{ExitCode: -1, Err: errors.New("Archify CLI script is not available")}
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	commandArgs := append([]string{r.ScriptPath}, args...)
	command := exec.CommandContext(ctx, r.NodePath, commandArgs...)
	runtime.ConfigureCommand(command)
	command.Dir = r.WorkspaceRoot
	environment := append([]string{}, os.Environ()...)
	environment = append(environment,
		"NO_COLOR=1",
		"ARCHIFY_CHECK_MAX_BUFFER=1073741824",
	)
	if strings.TrimSpace(r.BrowserPath) != "" {
		environment = append(environment, "ARCHIFY_CHROME="+r.BrowserPath)
	}
	command.Env = environment

	var stdout, stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr
	err := command.Run()
	result := RunResult{
		Stdout:   stdout.String(),
		Stderr:   stderr.String(),
		Duration: time.Since(started),
	}
	if err != nil {
		result.Err = err
		var exitError *exec.ExitError
		if errors.As(err, &exitError) {
			result.ExitCode = exitError.ExitCode()
		} else {
			result.ExitCode = -1
		}
		if ctx.Err() == context.DeadlineExceeded {
			result.Err = fmt.Errorf("Archify CLI timed out after %s", timeout)
		}
	}
	return result
}
