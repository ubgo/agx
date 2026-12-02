package picker

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/agx/internal/apperr"
)

// interruptAfter is when TestFzfInterrupted cancels the running fzf.
const interruptAfter = 500 * time.Millisecond

// rows is a small list of chats: one id is all digits, so a number that
// is not a row number is searched for.
var rows = []Item{
	{Label: "fix login flow    ~/projects/acme  0f3a9c2b", Search: "0f3a9c2b-1111-4000-8000-000000000001"},
	{Label: "review the API    ~/projects/acme  7b1d4e20", Search: "7b1d4e20-2222-4000-8000-000000000002"},
	{Label: "fix build cache   ~/projects/widgets  20250101", Search: "2025010199"},
}

// line is a Line picker over the scripted answers, and its output.
func line(answers string) (*Line, *bytes.Buffer) {
	var out bytes.Buffer
	return NewLine(strings.NewReader(answers), &out, -1), &out
}

func TestLineChooseNumber(t *testing.T) {
	l, _ := line("2\n")
	i, err := l.Choose(t.Context(), "Resume which conversation?", rows)
	if err != nil || i != 1 {
		t.Fatalf("got %d %v", i, err)
	}
}

// TestLineChooseTextOneMatch: text that matches one row picks it, also
// through Search (a full id the row shows only the start of).
func TestLineChooseTextOneMatch(t *testing.T) {
	for _, tc := range []struct {
		answer string
		want   int
	}{
		{"review", 1},
		{"REVIEW api", 1}, // every word, any case, any order
		{"2222-4000", 1},  // hidden full id
		{"widgets", 2},
		{"2025010199", 2}, // all digits, not a row number: searched
	} {
		l, out := line(tc.answer + "\n")
		i, err := l.Choose(t.Context(), "Resume which conversation?", rows)
		if err != nil || i != tc.want {
			t.Fatalf("%q: got %d %v", tc.answer, i, err)
		}
		if !strings.Contains(out.String(), "picked: "+rows[tc.want].Label) {
			t.Fatalf("%q: output %q", tc.answer, out.String())
		}
	}
}

// TestLineChooseTextNarrows: text with several matches shows only them,
// numbered afresh; the number picks among the shown rows.
func TestLineChooseTextNarrows(t *testing.T) {
	l, out := line("fix\n2\n")
	i, err := l.Choose(t.Context(), "Resume which conversation?", rows)
	if err != nil || i != 2 {
		t.Fatalf("got %d %v", i, err)
	}
	o := out.String()
	if !strings.Contains(o, `Resume which conversation? (matching "fix")`) || !strings.Contains(o, "  2) fix build cache") || !strings.Contains(o, "choose 1-2 or type to search") {
		t.Fatalf("output %q", o)
	}
}

// TestLineChooseTextNoMatch: no match says so and asks again over the
// same rows.
func TestLineChooseTextNoMatch(t *testing.T) {
	l, out := line("nothing-here\n1\n")
	i, err := l.Choose(t.Context(), "Resume which conversation?", rows)
	if err != nil || i != 0 {
		t.Fatalf("got %d %v", i, err)
	}
	if !strings.Contains(out.String(), `no row matches "nothing-here"`) {
		t.Fatalf("output %q", out.String())
	}
}

func TestLineChooseDismissed(t *testing.T) {
	for _, answers := range []string{"\n", "", "fix\n\n", "\x1b\n"} {
		l, _ := line(answers)
		_, err := l.Choose(t.Context(), "t", rows)
		if apperr.As(err).Code != apperr.CodeDismissed {
			t.Fatalf("%q: %v", answers, err)
		}
	}
}

// TestLineChecklistSearch: a search narrows the checklist; numbers and
// all then refer to the shown rows; one match is never ticked alone.
func TestLineChecklistSearch(t *testing.T) {
	for _, tc := range []struct {
		answers string
		want    []int
	}{
		{"1 3\n", []int{0, 2}},
		{"1,1\n", []int{0}},
		{"all\n", []int{0, 1, 2}},
		{"fix\n2\n", []int{2}},
		{"fix\nall\n", []int{0, 2}},
		{"review\n1\n", []int{1}},
		{"zzz\n2\n", []int{1}},
	} {
		l, _ := line(tc.answers)
		got, err := l.Checklist(t.Context(), "Move which conversations?", rows)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Fatalf("%q: got %v %v", tc.answers, got, err)
		}
	}
}

func TestLineInterrupted(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close(); _ = w.Close() })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	_, err = NewLine(r, &bytes.Buffer{}, -1).Choose(ctx, "t", rows)
	if apperr.As(err).Code != apperr.CodeInterrupted {
		t.Fatalf("%v", err)
	}
}

// fakeFzf writes an executable "fzf" shell script running body into a
// new folder and returns the folder. body sees the rows on stdin and
// $ARGS, a file to record its arguments in. The tests of this file never
// run in parallel: a script written while another test forks can fail
// to start with ETXTBSY.
func fakeFzf(t *testing.T, body string) (dir, args string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake fzf is a shell script")
	}
	dir = t.TempDir()
	args = filepath.Join(dir, "args")
	script := "#!/bin/sh\nARGS='" + args + "'\nprintf '%s\\n' \"$@\" > \"$ARGS\"\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, "fzf"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir, args
}

// lookupOf is an environment holding only vars.
func lookupOf(vars map[string]string) func(string) (string, bool) {
	return func(k string) (string, bool) { v, ok := vars[k]; return v, ok }
}

// fzfPicker is New over a PATH holding only the fake fzf.
func fzfPicker(t *testing.T, body string) (*Fzf, string) {
	t.Helper()
	dir, args := fakeFzf(t, body)
	pk, ok := New(strings.NewReader(""), &bytes.Buffer{}, -1, lookupOf(map[string]string{"PATH": dir})).(*Fzf)
	if !ok {
		t.Fatal("New did not pick fzf")
	}
	return pk, args
}

// TestFzfChoose: the rows reach fzf as "index<TAB>row" with the search
// text dimmed after the row; fzf's line comes back as that index.
func TestFzfChoose(t *testing.T) {
	pk, args := fzfPicker(t, `grep -m1 -- '2222-4000'`)
	i, err := pk.Choose(t.Context(), "Resume which conversation?", rows)
	if err != nil || i != 1 {
		t.Fatalf("got %d %v", i, err)
	}
	b, err := os.ReadFile(args)
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, want := range []string{"--with-nth=2..", "--delimiter=\t", "--ansi", "--no-sort", "--header=Resume which conversation?"} {
		if !slices.Contains(got, want) {
			t.Fatalf("args %q lack %q", got, want)
		}
	}
	if slices.Contains(got, "--multi") {
		t.Fatalf("Choose ran --multi: %q", got)
	}
}

func TestFzfRow(t *testing.T) {
	got := fzfRow(Item{Label: "a\tb", Detail: "d\x1b[31m", Search: "s\nt"})
	if got != "a b   d[31m   "+dimOn+"s t"+dimOff {
		t.Fatalf("row %q", got)
	}
	if fzfRow(Item{Label: "plain"}) != "plain" {
		t.Fatal("a plain label changed")
	}
}

func TestFzfChecklist(t *testing.T) {
	pk, args := fzfPicker(t, `grep -- 'fix'`)
	got, err := pk.Checklist(t.Context(), "Move which conversations?", rows)
	if err != nil || !slices.Equal(got, []int{0, 2}) {
		t.Fatalf("got %v %v", got, err)
	}
	b, err := os.ReadFile(args)
	if err != nil || !strings.Contains(string(b), "--multi\n") || !strings.Contains(string(b), "--header=Move which conversations?  ("+fzfMultiHint+")") {
		t.Fatalf("args %q %v", b, err)
	}
}

// TestFzfExits: Esc/Ctrl-C (130) and an empty match (1) are dismissals;
// any other failure or an unreadable answer is an I/O failure.
func TestFzfExits(t *testing.T) {
	for _, tc := range []struct {
		body string
		want apperr.Code
	}{
		{"exit 130", apperr.CodeDismissed},
		{"exit 1", apperr.CodeDismissed},
		{"exit 2", apperr.CodeIO},
		{"echo nonsense", apperr.CodeIO},
		{"printf '9\\tx\\n'", apperr.CodeIO},
	} {
		pk, _ := fzfPicker(t, "cat >/dev/null; "+tc.body)
		_, err := pk.Choose(t.Context(), "t", rows)
		if apperr.As(err).Code != tc.want {
			t.Fatalf("%s: %v", tc.body, err)
		}
	}
	pk, _ := fzfPicker(t, "exit 0")
	if _, err := pk.Choose(t.Context(), "t", nil); apperr.As(err).Code != apperr.CodeDismissed {
		t.Fatalf("no rows: %v", err)
	}
}

func TestFzfInterrupted(t *testing.T) {
	// Ctrl-C while fzf runs: the cancelled ctx stops fzf and wins over
	// fzf's own exit status.
	pk, _ := fzfPicker(t, "cat >/dev/null; exec sleep 30")
	ctx, cancel := context.WithTimeout(t.Context(), interruptAfter)
	defer cancel()
	start := time.Now()
	if _, err := pk.Choose(ctx, "t", rows); apperr.As(err).Code != apperr.CodeInterrupted {
		t.Fatalf("%v", err)
	}
	if time.Since(start) > 10*time.Second {
		t.Fatal("fzf was not stopped")
	}
}

// TestNew: fzf on PATH is used unless AGX_PICKER=plain; no fzf, the
// numbered list.
func TestNew(t *testing.T) {
	dir, _ := fakeFzf(t, "exit 0")
	for _, tc := range []struct {
		vars map[string]string
		fzf  bool
	}{
		{map[string]string{"PATH": dir}, true},
		{map[string]string{"PATH": "/nonexistent" + string(filepath.ListSeparator) + dir}, true},
		{map[string]string{"PATH": dir, EnvPicker: "auto"}, true},
		{map[string]string{"PATH": dir, EnvPicker: PickerPlain}, false},
		{map[string]string{"PATH": t.TempDir()}, false},
		{map[string]string{}, false},
	} {
		_, isFzf := New(strings.NewReader(""), &bytes.Buffer{}, -1, lookupOf(tc.vars)).(*Fzf)
		if isFzf != tc.fzf {
			t.Fatalf("%v: fzf %v", tc.vars, isFzf)
		}
	}
}
