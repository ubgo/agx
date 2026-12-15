package run

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
)

// Limits of a captured program's output: Capture runs store programs
// (gopass) whose answer is one entry, never a stream to keep.
const (
	// maxCaptureOutput caps stdout.
	maxCaptureOutput = 1 << 20
	// maxCaptureStderr caps the stderr kept for an error message.
	maxCaptureStderr = 4 << 10
)

// ErrCaptureOutput is a program that printed more than maxCaptureOutput.
var ErrCaptureOutput = errors.New("printed too much output")

// Capture runs the program path with args (never through a shell), with
// stdin as its standard input (nil = no input, so it cannot stop to ask
// a question), and returns what it wrote to stdout and stderr. err is
// the process error: an *exec.ExitError carries the exit code, and
// exec.ErrNotFound means the program is missing. ctx bounds the run.
// Secrets a caller hands the program go through stdin, never args, so
// they never show in the process list.
func Capture(ctx context.Context, path string, args []string, stdin []byte) (stdout, stderr []byte, err error) {
	c := exec.CommandContext(ctx, path, args...)
	if stdin != nil {
		c.Stdin = bytes.NewReader(stdin)
	}
	var out, errOut limitedBuffer
	out.max, errOut.max = maxCaptureOutput, maxCaptureStderr
	c.Stdout, c.Stderr = &out, &errOut
	c.WaitDelay = filterWaitDelay
	err = c.Run()
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil
	}
	if err == nil && out.over {
		err = fmt.Errorf("%w (more than %d bytes)", ErrCaptureOutput, maxCaptureOutput)
	}
	return out.Bytes(), errOut.Bytes(), err
}
