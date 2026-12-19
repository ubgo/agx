package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/agentio/agenttest"

	"github.com/ubgo/agx/internal/apperr"
)

// A stale Codex login. agx never refreshes a vendor CLI's own login, so
// a Codex home left unused for days keeps an old access token in its
// auth.json, and an id_token whose plan claim is as of that refresh.
//
// Regression (reported on v0.4.25): `agx usage --profile codex` said only
// `no row answered: codex (rejected)` and `agx profile list` kept showing
// the plan from the old token (Free) while the account was on Pro; one
// `codex exec` refreshed it. agx must say the login is stale and name
// the fix, and never show a token.

// codexWhamPath is the Codex usage endpoint the fake vendor answers.
const codexWhamPath = "/backend-api/wham/usage"

// Synthetic token parts: a fake signature marks each token so a leak of
// either is found in any output.
const (
	staleAccessSig = "fake-access-signature-STALEVALUE"
	staleIDSig     = "fake-id-signature-STALEVALUE"
)

// fakeJWT is an unsigned JWT with claims and sig: the shape Codex keeps
// in auth.json, with made-up values.
func fakeJWT(t *testing.T, claims map[string]any, sig string) string {
	t.Helper()
	b, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc.EncodeToString(b) + "." + sig
}

// codexAuth is an auth.json of a ChatGPT login whose access token
// expires at accessExp and whose id_token names plan and email.
func codexAuth(t *testing.T, accessExp time.Time, plan, email string, refreshed time.Time) (body, access, id string) {
	t.Helper()
	access = fakeJWT(t, map[string]any{"exp": accessExp.Unix(), "https://api.openai.com/auth": map[string]any{"chatgpt_account_id": "acct-demo"}}, staleAccessSig)
	id = fakeJWT(t, map[string]any{"exp": refreshed.Add(time.Hour).Unix(), "email": email,
		"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": plan, "chatgpt_account_id": "acct-demo"}}, staleIDSig)
	b, err := json.Marshal(map[string]any{"auth_mode": "chatgpt", "OPENAI_API_KEY": nil, "last_refresh": refreshed.Format(time.RFC3339),
		"tokens": map[string]any{"id_token": id, "access_token": access, "refresh_token": "fake-refresh-STALEVALUE", "account_id": "acct-demo"}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b), access, id
}

// staleConfig: codex on the default home (its access token expired two
// days ago), codexw on its own home (a token the server refuses).
const staleConfig = `{
  "version": 1,
  "profiles": {
    "codex": { "agent": "codex", "home": "~/.codex" },
    "codexw": { "agent": "codex", "home": "~/.codex-work" }
  }
}`

// staleMachine writes both Codex homes, last refreshed five days before
// the fixture clock, and returns every token value written.
func staleMachine(t *testing.T) (*machine, *fakeVendor, []string) {
	t.Helper()
	m := newMachine(t, staleConfig)
	now := agenttest.FixedNow()
	refreshed := now.Add(-5 * 24 * time.Hour)
	expired, a1, i1 := codexAuth(t, now.Add(-2*24*time.Hour), "free", "alice@example.com", refreshed)
	refused, a2, i2 := codexAuth(t, now.Add(5*24*time.Hour), "free", "bob@example.com", refreshed)
	m.f.WriteFile(filepath.Join(m.f.HomeDir(".codex"), "auth.json"), expired, 0o600)
	m.f.WriteFile(filepath.Join(m.f.HomeDir(".codex-work"), "auth.json"), refused, 0o600)
	for _, dir := range []string{".codex", ".codex-work"} {
		// File store: the login is read from auth.json, never a keyring.
		m.f.WriteFile(filepath.Join(m.f.HomeDir(dir), "config.toml"), "cli_auth_credentials_store = \"file\"\n", 0o600)
	}
	fv := sharedVendor(t, m)
	return m, fv, []string{a1, i1, a2, i2, staleAccessSig, staleIDSig, "fake-refresh-STALEVALUE"}
}

// sharedVendor points m at a fake vendor that knows no token, so every
// request is refused (401).
func sharedVendor(t *testing.T, m *machine) *fakeVendor {
	t.Helper()
	fv := newFakeVendor(t, map[string]account{})
	u, err := url.Parse(fv.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	m.rt = redirect{to: u}
	return fv
}

// noToken fails when any token value appears in out.
func noToken(t *testing.T, what, out string, tokens []string) {
	t.Helper()
	for _, tok := range tokens {
		if strings.Contains(out, tok) {
			t.Errorf("%s shows a token value", what)
		}
	}
}

// TestUsageCodexStaleLogin: an expired access token is refused before any
// request, a refused one after one; both rows say the login is stale and
// how to refresh it, the plan from the old token is marked stale, the
// command's error names the fix, and no token appears anywhere.
func TestUsageCodexStaleLogin(t *testing.T) {
	m, fv, tokens := staleMachine(t)
	rep, err := m.app(t).Usage(context.Background(), UsageOptions{Agent: "codex"})
	if err == nil {
		t.Fatal("no error with every row stale")
	}
	exp := rowNamed(t, rep.Rows, "codex")
	wantFix := "run codex once to refresh it, or codex login"
	wantExp := "stale login: the saved access token expired at " + agenttest.FixedNow().Add(-2*24*time.Hour).UTC().Format(time.RFC3339) + "; " + wantFix
	if exp.Status != StatusExpired || exp.Fix != wantFix || exp.Reason != wantExp || exp.PlanLabel == "" || !exp.PlanStale {
		t.Errorf("expired row: status %s fix %q reason %q plan %q stale %v", exp.Status, exp.Fix, exp.Reason, exp.PlanLabel, exp.PlanStale)
	}
	ref := rowNamed(t, rep.Rows, "codexw")
	home := filepath.Join(m.f.Home, ".codex-work")
	wantRefFix := "run codex once in this home to refresh it, or CODEX_HOME=" + home + " codex login"
	if ref.Status != StatusRejected || ref.Fix != wantRefFix || ref.Reason != "stale login: the server refused the saved access token; "+wantRefFix || !ref.PlanStale {
		t.Errorf("refused row: status %s fix %q reason %q stale %v", ref.Status, ref.Fix, ref.Reason, ref.PlanStale)
	}
	if n := fv.count(codexWhamPath); n != 1 {
		t.Errorf("usage requests %d, want 1 (none for the expired token)", n)
	}
	msg := apperr.Text(err)
	if !strings.Contains(msg, "codex (expired: stale login; "+wantFix+")") || !strings.Contains(msg, "codexw (rejected: stale login; "+wantRefFix+")") {
		t.Errorf("error %q", msg)
	}
	b, jerr := json.Marshal(rep)
	if jerr != nil {
		t.Fatal(jerr)
	}
	noToken(t, "usage --json", string(b)+msg, tokens)
}

// TestUsageClaudeStaleLogin: the same class for Claude: a home whose
// stored login expired says stale login and names Claude's own fix.
func TestUsageClaudeStaleLogin(t *testing.T) {
	m := newMachine(t, `{"version":1,"profiles":{"side":{"agent":"claude","home":"~/.claude-side"}}}`)
	expired := agenttest.FixedNow().Add(-time.Hour)
	m.claudeHome(".claude-side", "fake-token-CLAUDESTALE", expired, 0, 0)
	rep, err := m.app(t).Usage(context.Background(), UsageOptions{})
	r := rowNamed(t, rep.Rows, "side")
	if err == nil || r.Status != StatusExpired || !strings.HasPrefix(r.Reason, "stale login: the saved access token expired at ") ||
		!strings.HasPrefix(r.Fix, "run claude once in this home to refresh it, or CLAUDE_CONFIG_DIR=") || !strings.Contains(r.Fix, " claude auth login") {
		t.Errorf("row %s reason %q fix %q err %v", r.Status, r.Reason, r.Fix, err)
	}
	if strings.Contains(fmt.Sprintf("%+v %v", rep, err), "fake-token-CLAUDESTALE") {
		t.Error("token in output")
	}
}

// TestProfileListCodexStaleLogin: profile list (disk only) shows the
// expired login as expired, its plan as stale and the fix; the refused
// one still reads ok locally (only the server knows), and no token
// appears.
func TestProfileListCodexStaleLogin(t *testing.T) {
	m, fv, tokens := staleMachine(t)
	rows, _, err := m.app(t).ProfileList(context.Background(), ProfileListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]ProfileRow{}
	for _, r := range rows {
		byName[r.Name] = r
	}
	exp := byName["codex"]
	if exp.State != LoginStateExpired || !exp.PlanStale || exp.PlanLabel == "" || exp.Fix != "run codex once to refresh it, or codex login" || exp.Account != "alice@example.com" {
		t.Errorf("expired %+v", exp)
	}
	if ok := byName["codexw"]; ok.State != LoginStateOK || ok.PlanStale || ok.Fix != "" {
		t.Errorf("locally fine %+v", ok)
	}
	if n := fv.count(codexWhamPath); n != 0 {
		t.Errorf("profile list sent %d requests", n)
	}
	noToken(t, "profile list", fmt.Sprintf("%+v", rows), tokens)
}
