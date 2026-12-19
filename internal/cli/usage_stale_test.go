package cli_test

import (
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/agx/internal/testkit"
)

// The stale Codex login through the real binary: the access token in
// auth.json expired two days ago, so agentio refuses it before any
// request (the binary's network is real, so only this case is tested
// here; a token the server refuses is covered in internal/app).

// Synthetic token markers: a leak of any token shows one of them.
const (
	cliStaleAccess  = "fake-access-signature-CLISTALE"
	cliStaleID      = "fake-id-signature-CLISTALE"
	cliStaleRefresh = "fake-refresh-CLISTALE"
)

// cliJWT is an unsigned JWT with made-up claims and signature sig.
func cliJWT(t *testing.T, claims map[string]any, sig string) string {
	t.Helper()
	b, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding
	return enc.EncodeToString([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + enc.EncodeToString(b) + "." + sig
}

// staleCodexMachine is one Codex profile on the default home whose saved
// login was refreshed five days ago and whose access token expired two
// days ago; it returns every token value written.
func staleCodexMachine(t *testing.T) (*testkit.Fixture, []string) {
	t.Helper()
	f := testkit.New(t)
	f.WriteConfig(`{"version":1,"profiles":{"codex":{"agent":"codex","home":"~/.codex"}}}`)
	now := time.Now()
	refreshed := now.Add(-5 * 24 * time.Hour)
	access := cliJWT(t, map[string]any{"exp": now.Add(-2 * 24 * time.Hour).Unix()}, cliStaleAccess)
	id := cliJWT(t, map[string]any{"exp": refreshed.Add(time.Hour).Unix(), "email": "alice@example.com",
		"https://api.openai.com/auth": map[string]any{"chatgpt_plan_type": "free"}}, cliStaleID)
	b, err := json.Marshal(map[string]any{"auth_mode": "chatgpt", "last_refresh": refreshed.UTC().Format(time.RFC3339),
		"tokens": map[string]any{"id_token": id, "access_token": access, "refresh_token": cliStaleRefresh, "account_id": "acct-demo"}})
	if err != nil {
		t.Fatal(err)
	}
	home := f.HomeDir(".codex")
	f.WriteFile(filepath.Join(home, "auth.json"), string(b), 0o600)
	f.WriteFile(filepath.Join(home, "config.toml"), "cli_auth_credentials_store = \"file\"\n", 0o600)
	return f, []string{access, id, cliStaleAccess, cliStaleID, cliStaleRefresh}
}

// TestUsageCodexStaleLoginCLI: agx usage (text and --json) and agx
// profile list (text and --json) say the login is stale and how to
// refresh it, and never print a token.
func TestUsageCodexStaleLoginCLI(t *testing.T) {
	f, tokens := staleCodexMachine(t)
	fix := "run codex once to refresh it, or codex login"
	var all strings.Builder
	// Every row failed, so usage prints no rows: the error names the fix.
	r := f.Run("usage", "--profile", "codex", "--tz", "UTC")
	all.WriteString(r.Stdout + r.Stderr)
	if r.Code != 1 || !strings.Contains(r.Stderr, "no row answered: codex (expired: stale login; "+fix+")") {
		t.Errorf("usage text: code %d\n%s\n%s", r.Code, r.Stdout, r.Stderr)
	}
	r = f.Run("usage", "--profile", "codex", "--json")
	all.WriteString(r.Stdout + r.Stderr)
	if !strings.Contains(r.Stdout, "stale login; "+fix) {
		t.Errorf("usage --json: %s", r.Stdout)
	}
	r = f.Run("profile", "list")
	all.WriteString(r.Stdout + r.Stderr)
	if r.Code != 0 || !strings.Contains(r.Stdout, "expired") || !strings.Contains(r.Stdout, "(stale)") || !strings.Contains(r.Stdout, "codex: stale login; "+fix) {
		t.Errorf("profile list: code %d\n%s\n%s", r.Code, r.Stdout, r.Stderr)
	}
	r = f.Run("profile", "list", "--json")
	all.WriteString(r.Stdout + r.Stderr)
	if !strings.Contains(r.Stdout, "plan_stale") {
		t.Errorf("profile list --json: %s", r.Stdout)
	}
	for _, tok := range tokens {
		if strings.Contains(all.String(), tok) {
			t.Errorf("a token value is printed")
		}
	}
}
