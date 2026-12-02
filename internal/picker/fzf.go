package picker

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/ubgo/agentio"

	"github.com/ubgo/agx/internal/apperr"
	"github.com/ubgo/agx/internal/run"
)

// EnvPicker names the environment variable that chooses the picker:
// "plain" forces the numbered list even when fzf is installed (tests, a
// terminal or tmux setup where fzf misbehaves); anything else, or unset,
// uses fzf when it is on PATH.
const EnvPicker = "AGX_PICKER"

// PickerPlain is the EnvPicker value that forces the numbered list.
const PickerPlain = "plain"

// fzf details, as agx v0.3 ran it.
const (
	fzfBin = "fzf"
	// fzfCancelled is fzf's exit status for Esc and Ctrl-C.
	fzfCancelled = 130
	// fzfNoMatch is fzf's exit status when Enter met an empty match.
	fzfNoMatch = 1
	// fzfHeight keeps fzf inline below the prompt, not full screen.
	fzfHeight = "40%"
	// fzfSep separates the hidden row index from the shown text.
	fzfSep = "\t"
	// dimOn and dimOff wrap Item.Search (fzf --ansi strips them before
	// matching, so the dimmed text still matches).
	dimOn  = "\x1b[2m"
	dimOff = "\x1b[0m"
	// fzfMultiHint is the key help of the multi-select header.
	fzfMultiHint = "Tab: mark · Ctrl-A: all · Enter: accept · Esc: cancel"
)

// New is the terminal picker: Fzf when fzf is on lookup's PATH and
// AGX_PICKER is not "plain", else Line. in and out are the terminal's
// stdin and stderr, fd stdin's descriptor (-1 = echo hidden input).
func New(in io.Reader, out io.Writer, fd int, lookup func(string) (string, bool)) Picker {
	line := NewLine(in, out, fd)
	if v, _ := lookup(EnvPicker); strings.TrimSpace(v) == PickerPlain {
		return line
	}
	path, _ := lookup("PATH")
	if bin := findFzf(path); bin != "" {
		return &Fzf{Line: line, Bin: bin}
	}
	return line
}

// findFzf returns the fzf in the PATH list, or "". It searches the given
// list rather than the process's, so agx's injected environment decides;
// exec.LookPath on a joined path also tries Windows' PATHEXT endings.
func findFzf(path string) string {
	for _, dir := range filepath.SplitList(path) {
		if dir == "" {
			continue
		}
		if p, err := exec.LookPath(filepath.Join(dir, fzfBin)); err == nil {
			return p
		}
	}
	return ""
}

// Fzf is a Picker whose lists run fzf: type to filter (each Item's
// label, detail and search text), Enter picks, Tab marks in a checklist.
// fzf draws on the terminal itself; Confirm and Secret are Line's.
type Fzf struct {
	*Line
	// Bin is the fzf executable.
	Bin string
}

// Choose runs fzf over the items and returns the picked one.
func (f *Fzf) Choose(ctx context.Context, title string, items []Item) (int, error) {
	idx, err := f.run(ctx, title, items, false)
	if err != nil {
		return 0, err
	}
	return idx[0], nil
}

// Checklist runs fzf --multi: Tab marks rows, Enter accepts the marked
// rows (or the current one when none is marked), Ctrl-A marks all.
func (f *Fzf) Checklist(ctx context.Context, title string, items []Item) ([]int, error) {
	return f.run(ctx, title, items, true)
}

// run feeds "index<TAB>row" lines to fzf, shows only the row, and reads
// the indexes back. It returns at least one index or an error. Esc,
// Ctrl-C (fzf's raw mode reads it as a key) and an empty match are
// Dismissed; a cancelled ctx is Interrupted.
func (f *Fzf) run(ctx context.Context, title string, items []Item, multi bool) ([]int, error) {
	if len(items) == 0 {
		return nil, Dismissed()
	}
	var in bytes.Buffer
	for i, it := range items {
		in.WriteString(strconv.Itoa(i) + fzfSep + fzfRow(it) + "\n")
	}
	header := oneLine(title)
	args := []string{"--with-nth=2..", "--delimiter=" + fzfSep, "--ansi", "--prompt=> ",
		"--height=" + fzfHeight, "--reverse", "--no-sort"}
	if multi {
		header += "  (" + fzfMultiHint + ")"
		args = append(args, "--multi", "--bind=ctrl-a:toggle-all")
	}
	args = append(args, "--header="+header)
	// internal/run starts every process (archtest); fzf draws on the
	// terminal itself, so only its stdin and stdout are piped.
	var out bytes.Buffer
	code, err := run.RunAttached(ctx, f.Bin, agentio.Command{Path: fzfBin, Args: args}, &in, &out, f.Out)
	if err != nil {
		return nil, err
	}
	switch code {
	case 0:
	case fzfCancelled, fzfNoMatch:
		return nil, Dismissed()
	default:
		return nil, apperr.Failure(apperr.CodeIO, fmt.Sprintf("fzf exited with status %d", code))
	}
	var picked []int
	for _, line := range strings.Split(strings.TrimRight(out.String(), "\r\n"), "\n") {
		idx, _, _ := strings.Cut(line, fzfSep)
		n, err := strconv.Atoi(strings.TrimSpace(idx))
		if err != nil || n < 0 || n >= len(items) {
			return nil, apperr.Failure(apperr.CodeIO, fmt.Sprintf("fzf returned an unexpected selection %q", line))
		}
		picked = append(picked, n)
	}
	return picked, nil
}

// fzfRow is the shown text of one item: the label, the detail, and the
// search text dimmed, each made safe for one fzf line.
func fzfRow(it Item) string {
	row := oneLine(it.Label)
	if it.Detail != "" {
		row += "   " + oneLine(it.Detail)
	}
	if it.Search != "" {
		row += "   " + dimOn + oneLine(it.Search) + dimOff
	}
	return row
}

// oneLine turns tabs and line breaks into spaces and drops every other
// control character, so a title cannot break the row format or carry
// its own escape sequences into fzf --ansi.
func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			return ' '
		case r < ' ' || r == 0x7f:
			return -1
		}
		return r
	}, s)
}
