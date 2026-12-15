package login

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/ubgo/textdata/expand"
	gopassplugin "github.com/ubgo/textdata/plugins/gopass"

	"github.com/ubgo/agx/internal/apperr"
)

// ProgramRunner runs a program with args and stdin (nil = none) and
// returns what it wrote to stdout and stderr. err is the process error:
// one with an ExitCode() int method carries the exit status, and
// exec.ErrNotFound means the program is missing. The CLI supplies
// internal/run.Capture; tests may supply a fake.
type ProgramRunner func(ctx context.Context, path string, args []string, stdin []byte) (stdout, stderr []byte, err error)

// gopassExitNotFound is gopass's exit code for an entry that is not in
// the store (its ExitNotFound).
const gopassExitNotFound = 11

// gopassNotFoundText is the stable part of gopass's not-found message, a
// second signal for wrappers that do not keep the exit code.
const gopassNotFoundText = "not in the password store"

// redacted stands in for a value removed from a program's stderr.
const redacted = "[redacted]"

// GopassPath returns the entry path when tok is exactly one
// ${gopass:PATH} reference and nothing else: the only token reference
// agx can write back to. A path that gopass could read as a flag or that
// holds control characters is refused (ok false).
func GopassPath(tok string) (path string, ok bool) {
	if !strings.HasPrefix(tok, "${") || expand.MatchBrace(tok[1:]) != len(tok)-2 {
		return "", false
	}
	scheme, ref, ok := expand.SplitScheme(tok[2 : len(tok)-1])
	if !ok || !strings.EqualFold(scheme, gopassplugin.Scheme) || ref == "" || ref[0] == '-' {
		return "", false
	}
	for i := 0; i < len(ref); i++ {
		if ref[i] < 0x20 || ref[i] == 0x7f {
			return "", false
		}
	}
	return ref, true
}

// GopassWriter writes token values into gopass entries. The zero value
// is not usable; build it with NewGopassWriter.
type GopassWriter struct {
	run     ProgramRunner
	binary  string
	timeout time.Duration
}

// NewGopassWriter builds a writer that runs binary ("" = gopass on PATH)
// through run, each call bounded by CommandTimeout.
func NewGopassWriter(run ProgramRunner, binary string) *GopassWriter {
	if binary == "" {
		binary = gopassplugin.DefaultBinary
	}
	return &GopassWriter{run: run, binary: binary, timeout: CommandTimeout}
}

// WithTimeout returns a copy whose gopass calls stop after d.
func (w *GopassWriter) WithTimeout(d time.Duration) *GopassWriter {
	c := *w
	c.timeout = d
	return &c
}

// ReplaceFirstLine makes token line 1 of the gopass entry at path and
// keeps every other line of it byte for byte (gopass keeps notes such as
// the account below the secret). A missing entry is created holding just
// the token. It reads the entry raw (`gopass show -n -f`), then writes it
// whole with `gopass insert -f`, the content on stdin: the token is never
// in argv. label names the login in errors, which never repeat a value
// (a program's stderr is cut to one line and scrubbed of every line of
// the entry and of the token). Cost X (runs gopass twice).
func (w *GopassWriter) ReplaceFirstLine(ctx context.Context, label, path, token string) error {
	if w == nil || w.run == nil {
		return apperr.Unsupported(label + ": writing to gopass is not available in this build")
	}
	cur, found, err := w.call(ctx, label, path, "read", nil, []string{"show", "-n", "-f", "--nofuzzysearch", path}, token)
	if err != nil {
		return err
	}
	next := token + "\n"
	if found {
		next = replaceFirstLine(cur, token)
	}
	_, _, err = w.call(ctx, label, path, "write", []byte(next), []string{"insert", "-f", path}, token, cur)
	return err
}

// replaceFirstLine swaps line 1 of content for token, keeping the line
// ending and every byte after it.
func replaceFirstLine(content, token string) string {
	first, rest, hasRest := strings.Cut(content, "\n")
	if !hasRest {
		return token + "\n"
	}
	if strings.HasSuffix(first, "\r") {
		return token + "\r\n" + rest
	}
	return token + "\n" + rest
}

// call runs gopass once. A not-found entry is (found false, nil error) so
// ReplaceFirstLine can create it. secrets are values to scrub from the
// error (the token, the entry read before).
func (w *GopassWriter) call(ctx context.Context, label, path, verb string, stdin []byte, args []string, secrets ...string) (out string, found bool, err error) {
	if w.timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, w.timeout)
		defer cancel()
	}
	stdout, stderr, runErr := w.run(ctx, w.binary, args, stdin)
	if runErr == nil {
		return string(stdout), true, nil
	}
	detail := scrubLine(string(stderr), append(secrets, string(stdout))...)
	var coded interface{ ExitCode() int }
	switch {
	case errors.Is(runErr, context.Canceled):
		return "", false, apperr.Wrap(runErr, apperr.CodeInterrupted, apperr.ClassInterrupted, label+": interrupted")
	case errors.Is(runErr, exec.ErrNotFound):
		return "", false, apperr.Wrap(runErr, apperr.CodeSecret, apperr.ClassFailure, fmt.Sprintf("%s: gopass (%s) not found", label, w.binary))
	case ctx.Err() != nil:
		return "", false, apperr.Wrap(runErr, apperr.CodeSecret, apperr.ClassFailure, fmt.Sprintf("%s: gopass timed out after %s", label, w.timeout))
	case verb == "read" && ((errors.As(runErr, &coded) && coded.ExitCode() == gopassExitNotFound) || strings.Contains(detail, gopassNotFoundText)):
		return "", false, nil
	}
	msg := fmt.Sprintf("%s: gopass could not %s %s", label, verb, path)
	if errors.As(runErr, &coded) {
		msg += fmt.Sprintf(": exit %d", coded.ExitCode())
	}
	if detail != "" {
		msg += ": " + detail
	}
	return "", false, apperr.Wrap(runErr, apperr.CodeSecret, apperr.ClassFailure, msg)
}

// scrubLine is the first line of s with every non-empty line of each
// secret replaced by redacted: gopass never prints a value on stderr,
// and this keeps it that way for a wrapper that does.
func scrubLine(s string, secrets ...string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	for _, sec := range secrets {
		for _, l := range strings.Split(sec, "\n") {
			if l = strings.TrimSpace(l); l != "" {
				line = strings.ReplaceAll(line, l, redacted)
			}
		}
	}
	return strings.TrimSpace(line)
}
