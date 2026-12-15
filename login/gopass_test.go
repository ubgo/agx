package login_test

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/agx/internal/apperr"
	"github.com/ubgo/agx/login"
)

// TestGopassPath: only a token that is exactly one ${gopass:PATH}
// reference is writable.
func TestGopassPath(t *testing.T) {
	cases := []struct {
		tok, path string
		ok        bool
	}{
		{"${gopass:personal/claude/alice-oauth-token}", "personal/claude/alice-oauth-token", true},
		{"${GOPASS:a/b}", "a/b", true},
		{"${gopass:a b/c}", "a b/c", true},
		{"x${gopass:a/b}", "", false},
		{"${gopass:a/b}x", "", false},
		{"${gopass:a}${gopass:b}", "", false},
		{"${gopass:}", "", false},
		{"${gopass:-a}", "", false},
		{"${vault:a/b}", "", false},
		{"${ACME_TOKEN}", "", false},
		{"$(gopass show -o a)", "", false},
		{"fake-token-PLAIN", "", false},
		{"${gopass:a\x01b}", "", false},
	}
	for _, c := range cases {
		p, ok := login.GopassPath(c.tok)
		if p != c.path || ok != c.ok {
			t.Errorf("GopassPath(%q) = %q, %v; want %q, %v", c.tok, p, ok, c.path, c.ok)
		}
	}
}

// fakeStore is a ProgramRunner standing in for gopass over a map.
type fakeStore struct {
	entries map[string]string
	calls   [][]string
	// stdins are what each insert got on stdin.
	stdins []string
	// fail makes the named verb ("show", "insert") fail with stderr.
	fail, stderr string
}

// exitErr carries an exit code, as *exec.ExitError does.
type exitErr int

func (e exitErr) Error() string { return "exit status" }
func (e exitErr) ExitCode() int { return int(e) }

func (f *fakeStore) run(_ context.Context, _ string, args []string, stdin []byte) ([]byte, []byte, error) {
	f.calls = append(f.calls, args)
	path := args[len(args)-1]
	if f.fail == args[0] {
		return nil, []byte(f.stderr), exitErr(1)
	}
	switch args[0] {
	case "show":
		v, ok := f.entries[path]
		if !ok {
			return nil, []byte("entry is not in the password store"), exitErr(11)
		}
		return []byte(v), nil, nil
	case "insert":
		f.stdins = append(f.stdins, string(stdin))
		f.entries[path] = string(stdin)
		return nil, nil, nil
	}
	return nil, []byte("unexpected"), exitErr(2)
}

// TestReplaceFirstLine: line 1 changes, every other byte stays, the
// token never reaches argv, and a missing entry is created.
func TestReplaceFirstLine(t *testing.T) {
	const tok = "fake-token-NEW"
	cases := []struct{ name, before, after string }{
		{"notes", "fake-token-OLD\naccount: alice@example.com\nweekly_reset: mon\n", tok + "\naccount: alice@example.com\nweekly_reset: mon\n"},
		{"notes without final newline", "fake-token-OLD\nminted_at: 2026-12-01", tok + "\nminted_at: 2026-12-01"},
		{"blank lines kept", "fake-token-OLD\n\n\nnote\n", tok + "\n\n\nnote\n"},
		{"crlf", "fake-token-OLD\r\nnote\r\n", tok + "\r\nnote\r\n"},
		{"token only", "fake-token-OLD\n", tok + "\n"},
		{"token only, no newline", "fake-token-OLD", tok + "\n"},
	}
	for _, c := range cases {
		f := &fakeStore{entries: map[string]string{"a/b": c.before}}
		if err := login.NewGopassWriter(f.run, "").ReplaceFirstLine(context.Background(), "login alice", "a/b", tok); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if got := f.entries["a/b"]; got != c.after {
			t.Errorf("%s: %q, want %q", c.name, got, c.after)
		}
		for _, args := range f.calls {
			if strings.Contains(strings.Join(args, " "), tok) {
				t.Errorf("%s: token in argv %v", c.name, args)
			}
		}
		if got := strings.Join(f.calls[1], " "); got != "insert -f a/b" {
			t.Errorf("%s: insert argv %q", c.name, got)
		}
	}
	f := &fakeStore{entries: map[string]string{}}
	if err := login.NewGopassWriter(f.run, "").ReplaceFirstLine(context.Background(), "login alice", "new/entry", tok); err != nil {
		t.Fatal(err)
	}
	if f.entries["new/entry"] != tok+"\n" {
		t.Errorf("created %q", f.entries["new/entry"])
	}
}

// TestReplaceFirstLineErrors: failures name the login and the path,
// never a value, even when stderr repeats one; nothing is written after
// a failed read.
func TestReplaceFirstLineErrors(t *testing.T) {
	const tok = "fake-token-NEW"
	cases := []struct {
		name, fail, stderr, want string
	}{
		{"read fails", "show", "gpg: decryption failed: no secret key\nmore", "login alice: gopass could not read a/b: exit 1: gpg: decryption failed: no secret key"},
		{"write fails, new value echoed", "insert", "cannot store " + tok, "login alice: gopass could not write a/b: exit 1: cannot store [redacted]"},
		{"write fails, old value echoed", "insert", "was fake-token-OLD", "login alice: gopass could not write a/b: exit 1: was [redacted]"},
	}
	for _, c := range cases {
		f := &fakeStore{entries: map[string]string{"a/b": "fake-token-OLD\nnote\n"}, fail: c.fail, stderr: c.stderr}
		err := login.NewGopassWriter(f.run, "").ReplaceFirstLine(context.Background(), "login alice", "a/b", tok)
		ae := apperr.As(err)
		if err == nil || ae.Code != apperr.CodeSecret || ae.Message != c.want {
			t.Errorf("%s: %v", c.name, err)
		}
		if c.fail == "show" && len(f.stdins) > 0 {
			t.Errorf("%s: wrote after a failed read", c.name)
		}
	}
	missing := func(context.Context, string, []string, []byte) ([]byte, []byte, error) {
		return nil, nil, exec.ErrNotFound
	}
	err := login.NewGopassWriter(missing, "/no/gopass").ReplaceFirstLine(context.Background(), "login alice", "a/b", tok)
	if ae := apperr.As(err); ae.Message != "login alice: gopass (/no/gopass) not found" {
		t.Errorf("missing binary: %v", err)
	}
	slow := func(ctx context.Context, _ string, _ []string, _ []byte) ([]byte, []byte, error) {
		<-ctx.Done()
		return nil, nil, errors.New("killed")
	}
	err = login.NewGopassWriter(slow, "").WithTimeout(20*time.Millisecond).ReplaceFirstLine(context.Background(), "login alice", "a/b", tok)
	if ae := apperr.As(err); ae.Message != "login alice: gopass timed out after 20ms" {
		t.Errorf("timeout: %v", err)
	}
	err = login.NewGopassWriter(nil, "").ReplaceFirstLine(context.Background(), "login alice", "a/b", tok)
	if ae := apperr.As(err); ae.Code != apperr.CodeUnsupported {
		t.Errorf("no runner: %v", err)
	}
}
