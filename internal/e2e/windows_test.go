//go:build !windows

package e2e_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// knownWindowIDs are the probe window ids the hermetic fixtures cover
// (internal/app/usage_overage_test.go: 5h, 7d, overage; per-model
// windows are 7d_<scope>). A real answer with any other id is a window
// kind agx has no test for: add it to the fixtures and decide whether it
// can block before adding it here.
func knownWindowIDs() []string { return []string{"5h", "7d", "overage"} }

// scopedWeekPrefix starts a per-model weekly window id (7d_oi).
const scopedWeekPrefix = "7d_"

// TestClaudeProbeWindowKinds probes one real login once (a /v1/messages
// call of max_tokens 1, a few tokens of its quota) and fails when the
// answer carries a window kind the fixtures do not cover, so a new
// vendor window is found by a person before it reaches a pool.
//
//	AGX_E2E_CLAUDE=1 AGX_E2E_CLAUDE_LOGIN=NAME go test -count=1 -run TestClaudeProbeWindowKinds -v ./internal/e2e/
func TestClaudeProbeWindowKinds(t *testing.T) {
	if os.Getenv(envGate) != "1" {
		t.Skipf("set %s=1 and %s or %s: it probes a real login once", envGate, envLogin, envToken)
	}
	bin := buildAgx(t)
	key := realKey(t, bin)
	dir := t.TempDir()
	cfgDir := filepath.Join(dir, "cfg")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	keyFile := filepath.Join(dir, "key")
	if err := os.WriteFile(keyFile, key, 0o600); err != nil {
		t.Fatal(err)
	}
	config := fmt.Sprintf(`{"version":1,"default_agent":"claude",
 "logins":{"e2e":{"agents":["claude"],"kind":"oauth-token","token":"$(cat %s)"}}}`, keyFile)
	if err := os.WriteFile(filepath.Join(cfgDir, "config.jsonc"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	var out, errb bytes.Buffer
	cmd := exec.Command(bin, "usage", "--login", "e2e", "--json")
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, &out, &errb
	cmd.Env = append(os.Environ(), "AGX_CONFIG_DIR="+cfgDir)
	runErr := cmd.Run()
	if bytes.Contains(out.Bytes(), key) || bytes.Contains(errb.Bytes(), key) {
		t.Fatal("the key appeared in the output")
	}
	if runErr != nil {
		t.Fatalf("agx usage --login e2e --json: %v: %s", runErr, strings.TrimSpace(errb.String()))
	}
	var doc usageOutput
	if err := json.Unmarshal(out.Bytes(), &doc); err != nil {
		t.Fatalf("agx usage --json: %v", err)
	}
	ids := windowIDs(doc)
	if len(ids) == 0 {
		t.Fatalf("the probe answered no window:\n%s", out.String())
	}
	for _, id := range ids {
		if !knownWindow(id) {
			t.Errorf("window %q is not covered by the fixtures (internal/app/usage_overage_test.go): add it there and decide whether it can block", id)
		}
	}
	t.Logf("windows: %s", strings.Join(ids, ", "))
}

// knownWindow reports an id the fixtures cover.
func knownWindow(id string) bool {
	return slices.Contains(knownWindowIDs(), id) || strings.HasPrefix(id, scopedWeekPrefix) && len(id) > len(scopedWeekPrefix)
}

// usageOutput is the part of agx usage --json the test reads: each
// row's windows by id.
type usageOutput struct {
	Data []struct {
		Windows []struct {
			ID string `json:"id"`
		} `json:"windows"`
	} `json:"data"`
}

// windowIDs lists every row's window ids.
func windowIDs(u usageOutput) []string {
	var out []string
	for _, r := range u.Data {
		for _, w := range r.Windows {
			out = append(out, w.ID)
		}
	}
	return out
}
