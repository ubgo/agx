package app

import (
	"path/filepath"
	"time"

	"github.com/ubgo/agentio"
)

// A stale home login. agx never refreshes, copies or writes a vendor
// CLI's own login (rule): the vendor CLI refreshes it itself on its next
// run, or a new login replaces it. So when a home's saved access token
// has expired, or the vendor refuses it, agx says the login is stale and
// names both ways back, built from the agent's own binary and login
// command (agentio's LoginCommander), never from a token. A Codex home
// left unused for days is the common case: `agx usage` used to say only
// "rejected", and the plan read from the old token looked current.

// staleLoginWord starts every stale-login reason and note.
const staleLoginWord = "stale login"

// Details of a stale login, by what showed it.
const (
	staleRefused = "the server refused the saved access token"
	staleExpired = "the saved access token expired"
)

// staleStatus reports a home row status that means the home's saved
// login is stale: expired on disk, or refused by the vendor.
func staleStatus(s RowStatus) bool { return s == StatusExpired || s == StatusRejected }

// staleLoginFix is how to refresh a stale login in home h: run the agent
// once there, or log in again with its login command ("run codex once,
// or codex login"; a non-default home adds its home variable). Pure:
// the command is data, nothing runs.
func staleLoginFix(ag agentio.Agent, h agentio.Home) string {
	bin := ag.Spec().Binary
	run := "run " + bin + " once"
	if !h.IsDefault() {
		run += " in this home"
	}
	fix := run + " to refresh it"
	lc, ok := agentio.LoginCommanderOf(ag)
	if !ok {
		return fix
	}
	cmd, err := lc.LoginCommand(h, agentio.LoginBrowser)
	if err != nil {
		return fix
	}
	// The binary by name, as a person types it; ShellLine adds the home
	// variable of a non-default home and never a secret.
	cmd.Path = filepath.Base(cmd.Path)
	return fix + ", or " + cmd.Redacted().ShellLine()
}

// markStale rewrites a home row whose login is stale: the reason says
// so, what showed it and the fix, Fix carries the fix alone, and the
// plan label read from the old token is marked stale.
func markStale(j usageJob, r *UsageRow) {
	detail := staleRefused
	if r.Status == StatusExpired {
		detail = staleExpired
		if t := homeExpiry(j); t != nil {
			detail += " at " + t.UTC().Format(time.RFC3339)
		}
	}
	r.Fix = staleLoginFix(j.agent, j.home)
	r.Reason = staleLoginWord + ": " + detail + "; " + r.Fix
	r.PlanStale = r.PlanLabel != ""
}

// homeExpiry is when the home's saved access credential expires, read
// from the login on disk (agentio's identity reader: claims only, never
// a token); nil when unknown.
func homeExpiry(j usageJob) *time.Time {
	ir, ok := agentio.IdentityOf(j.agent)
	if !ok {
		return nil
	}
	id, err := ir.Identity(j.home)
	if err != nil {
		return nil
	}
	return id.ExpiresAt
}
