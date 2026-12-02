// Package picker asks the user at a terminal: pick one of a list, tick
// several, confirm, or type a hidden value. Every caller gets a Picker
// only when stdin and stderr are terminals; without one the caller must
// refuse with the named form of the command (no guessing, principle 4;
// exit 2, or 125 when launching).
//
// Two terminal implementations exist. Fzf runs fzf for the lists (type to
// filter, Enter picks) when it is installed; Line is the plain fallback,
// a numbered list on stderr and an answer line on stdin, that works in
// every terminal and in tmux, where typed text instead of a number
// filters the list. New picks one (AGX_PICKER=plain forces Line), and
// tests drive Line with scripted input.
package picker

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/term"

	"github.com/ubgo/agx/internal/apperr"
	"github.com/ubgo/agx/internal/textout"
)

// Item is one row of a list.
type Item struct {
	// Label is the main text ("claude").
	Label string
	// Detail is shown after the label ("default profile: personal").
	Detail string
	// Search is more text that typing matches (a full id, a whole title
	// the label cuts short). The numbered list never shows it; fzf shows
	// it dimmed after the row, since fzf only matches what it shows.
	Search string
}

// matches reports whether every word of query appears in the item's
// label, detail or search text, ignoring case.
func (it Item) matches(query string) bool {
	text := strings.ToLower(it.Label + " " + it.Detail + " " + it.Search)
	words := strings.Fields(strings.ToLower(query))
	for _, w := range words {
		if !strings.Contains(text, w) {
			return false
		}
	}
	return len(words) > 0
}

// filter returns the indexes of the items that match query.
func filter(items []Item, query string) []int {
	var out []int
	for i, it := range items {
		if it.matches(query) {
			out = append(out, i)
		}
	}
	return out
}

// Picker asks questions. Every method returns an apperr with class
// Dismissed when the user gives an empty answer (or Esc), and Interrupted
// when ctx is cancelled (Ctrl-C).
type Picker interface {
	// Choose returns the index of one item.
	Choose(ctx context.Context, title string, items []Item) (int, error)
	// Checklist returns the indexes of the ticked items (at least one).
	Checklist(ctx context.Context, title string, items []Item) ([]int, error)
	// Confirm asks a yes/no question; def is the answer for an empty line.
	Confirm(ctx context.Context, question string, def bool) (bool, error)
	// Secret reads a value without echo (a pasted token).
	Secret(ctx context.Context, prompt string) (string, error)
}

// Dismissed is the error for an empty answer (exit 1, edge 58).
func Dismissed() error {
	return apperr.New(apperr.CodeDismissed, apperr.ClassDismissed, "nothing chosen")
}

// NoTTY is the refusal for a picker without a terminal; named is the
// command line that avoids it.
func NoTTY(named string) error {
	return apperr.New(apperr.CodeNoTTY, apperr.ClassUsage, "no terminal for the picker; "+named)
}

// Line is a Picker over a reader and a writer (the terminal's stdin and
// stderr). fd is stdin's descriptor for hidden input; -1 = echo.
type Line struct {
	In  *bufio.Reader
	Out io.Writer
	FD  int
}

// NewLine builds a Line picker.
func NewLine(in io.Reader, out io.Writer, fd int) *Line {
	return &Line{In: bufio.NewReader(in), Out: out, FD: fd}
}

// esc is the Escape byte; a line holding it is a dismissal.
const esc = "\x1b"

// read reads one answer line, honouring ctx.
func (l *Line) read(ctx context.Context) (string, error) {
	type res struct {
		s   string
		err error
	}
	ch := make(chan res, 1)
	go func() {
		s, err := l.In.ReadString('\n')
		ch <- res{s, err}
	}()
	select {
	case <-ctx.Done():
		return "", apperr.Wrap(ctx.Err(), apperr.CodeInterrupted, apperr.ClassInterrupted, "interrupted")
	case r := <-ch:
		s := strings.TrimSpace(r.s)
		if r.err != nil && s == "" {
			return "", Dismissed()
		}
		if s == "" || strings.Contains(s, esc) {
			return "", Dismissed()
		}
		return s, nil
	}
}

// list prints the items at the indexes in view, numbered from 1.
func (l *Line) list(title string, items []Item, view []int) {
	ew := textout.New(l.Out)
	ew.Line(title)
	for n, i := range view {
		line := fmt.Sprintf("  %d) %s", n+1, items[i].Label)
		if items[i].Detail != "" {
			line += "   " + items[i].Detail
		}
		ew.Line(line)
	}
}

// all is the view of every item.
func all(n int) []int {
	out := make([]int, n)
	for i := range out {
		out[i] = i
	}
	return out
}

// number reads s as a row number of a list of n rows; ok is false for
// anything else, which callers treat as text to search for (an id that
// happens to be all digits included).
func number(s string, n int) (int, bool) {
	v, err := strconv.Atoi(s)
	if err != nil || v < 1 || v > n {
		return 0, false
	}
	return v - 1, true
}

// narrow filters every item by query. With no match it says so and
// keeps view; otherwise it returns the matching rows and the title
// that names the search.
func (l *Line) narrow(title string, items []Item, view []int, query string) ([]int, string) {
	m := filter(items, query)
	if len(m) == 0 {
		textout.New(l.Out).Line(fmt.Sprintf("no row matches %q", query))
		return view, ""
	}
	return m, fmt.Sprintf("%s (matching %q)", title, query)
}

// Choose prints the list and reads a number. Text instead of a number
// filters the whole list by it and asks again; when one row matches, it
// is the answer.
func (l *Line) Choose(ctx context.Context, title string, items []Item) (int, error) {
	view, shown := all(len(items)), title
	for {
		l.list(shown, items, view)
		textout.New(l.Out).Str("choose 1-" + strconv.Itoa(len(view)) + " or type to search (empty to cancel): ")
		s, err := l.read(ctx)
		if err != nil {
			return 0, err
		}
		if n, ok := number(s, len(view)); ok {
			return view[n], nil
		}
		next, t := l.narrow(title, items, view, s)
		if t == "" {
			continue
		}
		if len(next) == 1 {
			textout.New(l.Out).Line("picked: " + items[next[0]].Label)
			return next[0], nil
		}
		view, shown = next, t
	}
}

// Checklist prints the list and reads numbers separated by spaces or
// commas ("all" ticks every row shown). Any other answer filters the
// whole list by it and asks again; ticking always takes numbers, even
// when one row matches, so a search never ticks on its own.
func (l *Line) Checklist(ctx context.Context, title string, items []Item) ([]int, error) {
	view, shown := all(len(items)), title
	for {
		l.list(shown, items, view)
		textout.New(l.Out).Str("tick numbers (e.g. 1 3), all, or type to search (empty to cancel): ")
		s, err := l.read(ctx)
		if err != nil {
			return nil, err
		}
		if s == "all" {
			return slices.Clone(view), nil
		}
		if picked, ok := ticks(s, len(view)); ok {
			out := make([]int, len(picked))
			for k, n := range picked {
				out[k] = view[n]
			}
			return out, nil
		}
		if next, t := l.narrow(title, items, view, s); t != "" {
			view, shown = next, t
		}
	}
}

// ticks reads s as row numbers of a list of n rows, without repeats;
// ok is false unless every field is one.
func ticks(s string, n int) ([]int, bool) {
	var out []int
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r == ',' }) {
		v, ok := number(f, n)
		if !ok {
			return nil, false
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out, len(out) > 0
}

// Confirm reads y or n.
func (l *Line) Confirm(ctx context.Context, question string, def bool) (bool, error) {
	hint := " [y/N] "
	if def {
		hint = " [Y/n] "
	}
	textout.New(l.Out).Str(question + hint)
	s, err := l.read(ctx)
	if apperr.As(err).Code == apperr.CodeDismissed {
		return def, nil
	}
	if err != nil {
		return false, err
	}
	switch strings.ToLower(s) {
	case "y", "yes":
		return true, nil
	case "n", "no":
		return false, nil
	}
	return false, apperr.Usage(fmt.Sprintf("%q: answer y or n", s))
}

// Secret reads a value without echo when FD is a terminal.
func (l *Line) Secret(ctx context.Context, prompt string) (string, error) {
	textout.New(l.Out).Str(prompt)
	if l.FD >= 0 && term.IsTerminal(l.FD) {
		b, err := term.ReadPassword(l.FD)
		textout.New(l.Out).Line("")
		if err != nil {
			return "", apperr.Wrap(err, apperr.CodeIO, apperr.ClassFailure, "read: "+err.Error())
		}
		if strings.TrimSpace(string(b)) == "" {
			return "", Dismissed()
		}
		return string(b), nil
	}
	return l.read(ctx)
}
