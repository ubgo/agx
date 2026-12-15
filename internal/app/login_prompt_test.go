package app_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/ubgo/agentio"
	"github.com/ubgo/agentio/agenttest"

	"github.com/ubgo/agx/internal/app"
	"github.com/ubgo/agx/internal/apperr"
	"github.com/ubgo/agx/internal/picker"
	"github.com/ubgo/agx/internal/run"
)

// Token values of the prompt tests; all fake.
const (
	promptOld = "fake-token-OLDVALUE"
	promptNew = "fake-token-NEWVALUE"
)

// promptConfig has one login per value source login edit --prompt-token
// meets.
const promptConfig = `{
  "version": 1,
  "logins": {
    "alice": { "agents": ["claude"], "kind": "oauth-token", "token": "${gopass:personal/claude/alice-oauth-token}" },
    "bob": { "agents": ["claude"], "kind": "oauth-token", "stored": true },
    "plainval": { "agents": ["claude"], "kind": "oauth-token", "token": "` + promptOld + `" },
    "cmd": { "agents": ["claude"], "kind": "oauth-token", "token": "$(op read op://vault/key)" },
    "env": { "agents": ["claude"], "kind": "oauth-token", "token": "${ACME_TOKEN}" },
    "mixed": { "agents": ["claude"], "kind": "oauth-token", "token": "x${gopass:a/b}" },
    "helper": { "agents": ["claude"], "kind": "api-key-helper", "command": "acme-key" }
  }
}`

// aliceNotes are the lines below the token in alice's gopass entry; the
// write must keep them byte for byte.
const aliceNotes = "account: alice@example.com\nweekly_reset: mon 09:00\nminted_at: 2026-12-01\n"

// promptEnv is one prompt test's machine: the app, its config folder,
// the fake gopass store and the file the fake gopass logs its argv to.
type promptEnv struct {
	a       *app.App
	dir     string
	store   string
	argv    string
	probes  *int32
	cfgPath string
}

// fakeGopassScript is a gopass stand-in keeping entries as files under
// store: show prints the entry (-o: line 1), insert writes stdin. Every
// call appends its argv to argv. Tests here run serially: a script
// written while another test forks can fail to start with ETXTBSY.
func fakeGopassScript(store, argv string) string {
	return `#!/bin/sh
printf '%s\n' "$*" >> '` + argv + `'
for a; do p=$a; done
f='` + store + `'/"$p"
case "$1" in
  show)
    [ -f "$f" ] || { echo "entry is not in the password store" >&2; exit 11; }
    if [ "$2" = "-o" ]; then head -n 1 "$f"; else cat "$f"; fi ;;
  insert)
    mkdir -p "$(dirname "$f")" && cat > "$f" ;;
  *) echo "unexpected gopass call" >&2; exit 2 ;;
esac
`
}

// newPromptEnv builds the machine. pk is the terminal (nil = none). The
// host HTTP goes to a fake API that accepts only promptNew, so a probe
// never leaves the test.
func newPromptEnv(t *testing.T, pk picker.Picker) promptEnv {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("shell script fake")
	}
	var probes int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&probes, 1)
		if r.Header.Get("Authorization") != "Bearer "+promptNew {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		reset := strconv.FormatInt(agenttest.FixedNow().Unix()+3600, 10)
		w.Header().Set("anthropic-ratelimit-unified-5h-utilization", "0.12")
		w.Header().Set("anthropic-ratelimit-unified-5h-reset", reset)
		w.Header().Set("anthropic-ratelimit-unified-7d-utilization", "0.4")
		w.Header().Set("anthropic-ratelimit-unified-7d-reset", reset)
		_, _ = w.Write([]byte(`{}`)) // body unused by the prober
	}))
	t.Cleanup(srv.Close)
	to, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	e := promptEnv{probes: &probes, store: filepath.Join(home, "store"), argv: filepath.Join(home, "gopass-argv")}
	e.cfgPath = filepath.Join(home, ".agx", "config.jsonc")
	e.dir = filepath.Dir(e.cfgPath)
	write := func(path, data string, mode os.FileMode) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), mode); err != nil {
			t.Fatal(err)
		}
	}
	write(e.cfgPath, promptConfig, 0o644)
	write(filepath.Join(e.dir, "tokens.jsonc"), `{"tokens":{"bob":"`+promptOld+`"}}`, 0o600)
	write(filepath.Join(e.store, "personal/claude/alice-oauth-token"), promptOld+"\n"+aliceNotes, 0o600)
	gopass := filepath.Join(home, "bin", "gopass")
	write(gopass, fakeGopassScript(e.store, e.argv), 0o755)
	host := agenttest.NewHost(t, agenttest.WithUserHome(home), agenttest.WithHTTP(&http.Client{Transport: redirect{to}}))
	e.a = app.New(app.Deps{
		Host: host, Lookup: func(string) (string, bool) { return "", false }, ConfigFlag: e.cfgPath, Cwd: home,
		Picker: pk, GopassBinary: gopass, RunProgram: run.Capture,
	})
	return e
}

// read returns a file's content ("" when missing).
func (e promptEnv) read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// entry is alice's gopass entry as stored.
func (e promptEnv) entry(t *testing.T) string {
	return e.read(t, filepath.Join(e.store, "personal/claude/alice-oauth-token"))
}

// noValue fails when s holds either token.
func noValue(t *testing.T, what, s string) {
	t.Helper()
	for _, v := range []string{promptOld, promptNew} {
		if strings.Contains(s, v) {
			t.Errorf("%s holds a token value: %q", what, s)
		}
	}
}

// changeText is everything a LoginChange could show.
func changeText(ch app.LoginChange) string {
	s := ch.Info.Name + ch.Info.Source + ch.Info.Kind
	for _, w := range ch.Warnings {
		s += w.Message
	}
	if ch.Check != nil {
		s += ch.Check.Detail
	}
	return s
}

// TestLoginEditPromptTokenGopass: the pasted token becomes line 1 of the
// gopass entry the login's reference names; every note line stays, the
// config is not touched, the token goes through stdin and never argv,
// and the login is resolved again (--no-probe: no quota).
func TestLoginEditPromptTokenGopass(t *testing.T) {
	e := newPromptEnv(t, pastePicker{paste: "  " + promptNew + "\n"})
	before := e.read(t, e.cfgPath)
	ch, err := e.a.LoginEdit(context.Background(), app.LoginEditOptions{ID: "alice", Source: app.LoginSource{Prompt: true}, NoProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	if got, want := e.entry(t), promptNew+"\n"+aliceNotes; got != want {
		t.Errorf("entry:\n%q\nwant\n%q", got, want)
	}
	if e.read(t, e.cfgPath) != before {
		t.Error("config.jsonc changed; a gopass write leaves the reference as it is")
	}
	if strings.Contains(e.read(t, filepath.Join(e.dir, "tokens.jsonc")), "alice") {
		t.Error("tokens.jsonc gained alice")
	}
	noValue(t, "gopass argv", e.read(t, e.argv))
	if ch.Info.Source != "reference gopass" || !ch.Written {
		t.Errorf("info %+v", ch.Info)
	}
	if ch.Check == nil || ch.Check.Resolve != app.CheckOK || ch.Check.Probe != app.CheckSkipped || ch.Check.Detail != "--no-probe" {
		t.Errorf("check %+v", ch.Check)
	}
	if n := atomic.LoadInt32(e.probes); n != 0 {
		t.Errorf("--no-probe spent %d probes", n)
	}
	noValue(t, "change", changeText(ch))
}

// TestLoginEditPromptTokenGopassCreates: a reference whose entry does not
// exist yet gets one holding just the token.
func TestLoginEditPromptTokenGopassCreates(t *testing.T) {
	e := newPromptEnv(t, pastePicker{paste: promptNew})
	if err := os.Remove(filepath.Join(e.store, "personal/claude/alice-oauth-token")); err != nil {
		t.Fatal(err)
	}
	if _, err := e.a.LoginEdit(context.Background(), app.LoginEditOptions{ID: "alice", Source: app.LoginSource{Prompt: true}, NoProbe: true}); err != nil {
		t.Fatal(err)
	}
	if got := e.entry(t); got != promptNew+"\n" {
		t.Errorf("entry %q", got)
	}
}

// TestLoginEditPromptTokenProbes: without --no-probe the check probes the
// new token once and reports its windows; a rejected token is an error
// that says the token was saved.
func TestLoginEditPromptTokenProbes(t *testing.T) {
	e := newPromptEnv(t, pastePicker{paste: promptNew})
	ch, err := e.a.LoginEdit(context.Background(), app.LoginEditOptions{ID: "alice", Source: app.LoginSource{Prompt: true}})
	if err != nil {
		t.Fatal(err)
	}
	if ch.Check == nil || ch.Check.Probe != app.CheckOK || len(ch.Check.Windows) != 2 {
		t.Errorf("check %+v", ch.Check)
	}
	if n := atomic.LoadInt32(e.probes); n != 1 {
		t.Errorf("probes %d, want 1", n)
	}
	// A token the server rejects: saved, then reported as failed.
	e2 := newPromptEnv(t, pastePicker{paste: "fake-token-REJECTED"})
	ch, err = e2.a.LoginEdit(context.Background(), app.LoginEditOptions{ID: "bob", Source: app.LoginSource{Prompt: true}})
	ae := apperr.As(err)
	if err == nil || ae.Code != apperr.CodeSecret || !strings.Contains(ae.Message, "token rejected by the server") || !strings.Contains(ae.Message, "saved") {
		t.Fatalf("err %v", err)
	}
	if !ch.Written || ch.Check == nil || ch.Check.Probe != app.CheckFailed {
		t.Errorf("change %+v", ch)
	}
	if !strings.Contains(e2.read(t, filepath.Join(e2.dir, "tokens.jsonc")), "fake-token-REJECTED") {
		t.Error("rejected token not saved")
	}
}

// TestLoginEditPromptTokenStored: a stored login's value is replaced in
// tokens.jsonc, as --stdin does; a plain value in config moves there.
func TestLoginEditPromptTokenStored(t *testing.T) {
	e := newPromptEnv(t, pastePicker{paste: promptNew})
	ch, err := e.a.LoginEdit(context.Background(), app.LoginEditOptions{ID: "bob", Source: app.LoginSource{Prompt: true}, NoProbe: true})
	if err != nil {
		t.Fatal(err)
	}
	tokens := e.read(t, filepath.Join(e.dir, "tokens.jsonc"))
	if !strings.Contains(tokens, promptNew) || strings.Contains(tokens, promptOld) {
		t.Errorf("tokens.jsonc %s", tokens)
	}
	if ch.Info.Source != "stored (tokens.jsonc)" || ch.Check == nil || ch.Check.Resolve != app.CheckOK {
		t.Errorf("change %+v %+v", ch.Info, ch.Check)
	}
	if _, err := e.a.LoginEdit(context.Background(), app.LoginEditOptions{ID: "plainval", Source: app.LoginSource{Prompt: true}, NoProbe: true}); err != nil {
		t.Fatal(err)
	}
	if cfg := e.read(t, e.cfgPath); strings.Contains(cfg, promptOld) || !strings.Contains(cfg, `"stored": true`) {
		t.Errorf("config %s", cfg)
	}
	if e.read(t, e.argv) != "" {
		t.Error("gopass ran for a login without a gopass reference")
	}
}

// countingPicker counts Secret calls and answers with paste.
type countingPicker struct {
	pastePicker
	asked *int
}

func (p countingPicker) Secret(ctx context.Context, prompt string) (string, error) {
	*p.asked++
	return p.pastePicker.Secret(ctx, prompt)
}

// TestLoginEditPromptTokenUnwritable: a command, env or mixed reference
// and a helper login are refused before anything is asked or written,
// naming --stdin.
func TestLoginEditPromptTokenUnwritable(t *testing.T) {
	asked := 0
	e := newPromptEnv(t, countingPicker{pastePicker{paste: promptNew}, &asked})
	before := e.read(t, e.cfgPath)
	for _, c := range []struct{ id, msg string }{
		{"cmd", "login cmd reads its token from a $(...) command"},
		{"env", "login env reads its token from ${ACME_TOKEN}"},
		{"mixed", "agx can write only a token that is exactly one ${gopass:PATH} reference"},
		{"helper", "is an api-key-helper login"},
	} {
		_, err := e.a.LoginEdit(context.Background(), app.LoginEditOptions{ID: c.id, Source: app.LoginSource{Prompt: true}, NoProbe: true})
		ae := apperr.As(err)
		if err == nil || !strings.Contains(ae.Message, c.msg) {
			t.Errorf("%s: %v", c.id, err)
			continue
		}
		if c.id != "helper" && !strings.Contains(ae.Message+ae.Hint, "--stdin") {
			t.Errorf("%s: no --stdin alternative: %s / %s", c.id, ae.Message, ae.Hint)
		}
	}
	if asked != 0 {
		t.Errorf("asked %d times before refusing", asked)
	}
	if e.read(t, e.cfgPath) != before || e.read(t, e.argv) != "" {
		t.Error("something was written")
	}
}

// TestLoginEditPromptTokenNoTerminal: without a terminal the prompt is
// refused (no-tty) with the alternatives named; nothing is written.
func TestLoginEditPromptTokenNoTerminal(t *testing.T) {
	e := newPromptEnv(t, nil)
	_, err := e.a.LoginEdit(context.Background(), app.LoginEditOptions{ID: "alice", Source: app.LoginSource{Prompt: true}})
	ae := apperr.As(err)
	if ae.Code != apperr.CodeNoTTY || !strings.Contains(ae.Message, "--stdin") {
		t.Fatalf("err %+v", ae)
	}
	if e.entry(t) != promptOld+"\n"+aliceNotes || e.read(t, e.argv) != "" {
		t.Error("gopass was called or written")
	}
}

// dismissPicker dismisses the hidden prompt, as the line picker does for
// empty input at a terminal.
type dismissPicker struct{ pastePicker }

func (dismissPicker) Secret(context.Context, string) (string, error) { return "", picker.Dismissed() }

// TestLoginEditPromptTokenRefusedInput: an empty (dismissed or blank) or
// multi-line paste writes nothing.
func TestLoginEditPromptTokenRefusedInput(t *testing.T) {
	for _, c := range []struct {
		name string
		pk   picker.Picker
		code apperr.Code
	}{
		{"dismissed", dismissPicker{}, apperr.CodeDismissed},
		{"blank", pastePicker{paste: "   "}, apperr.CodeSecret},
		{"multi-line", pastePicker{paste: "fake-a\nfake-b"}, apperr.CodeSecret},
	} {
		e := newPromptEnv(t, c.pk)
		_, err := e.a.LoginEdit(context.Background(), app.LoginEditOptions{ID: "alice", Source: app.LoginSource{Prompt: true}, NoProbe: true})
		if apperr.As(err).Code != c.code {
			t.Errorf("%s: %v", c.name, err)
		}
		if e.entry(t) != promptOld+"\n"+aliceNotes {
			t.Errorf("%s: entry changed", c.name)
		}
		if strings.Contains(e.read(t, e.argv), "insert") {
			t.Errorf("%s: gopass insert ran", c.name)
		}
	}
}

// TestLoginAddPromptToken: --prompt-token on add is the same hidden
// prompt add shows with no source, said explicitly.
func TestLoginAddPromptToken(t *testing.T) {
	e := newPromptEnv(t, pastePicker{paste: promptNew})
	ch, err := e.a.LoginAdd(context.Background(), app.LoginAddOptions{Name: "carol", Agents: []agentio.ID{"claude"}, Kind: "oauth-token", Source: app.LoginSource{Prompt: true}})
	if err != nil {
		t.Fatal(err)
	}
	if ch.Info.SourceType != "stored" || !strings.Contains(e.read(t, filepath.Join(e.dir, "tokens.jsonc")), promptNew) {
		t.Errorf("info %+v", ch.Info)
	}
}
