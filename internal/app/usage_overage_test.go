package app

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/ubgo/agentio"
	"github.com/ubgo/agentio/agenttest"
	"github.com/ubgo/agentio/claude"
	"github.com/ubgo/agentio/pick"

	"github.com/ubgo/agx/login"
	"github.com/ubgo/agx/pool"
)

// extraUsageLabel is how agx shows Claude's Extra usage window: agentio
// labels it so from both the usage endpoint and the probe's overage
// headers (agentio claude v0.1.5; agx v0.4.27 relabelled it itself).
const extraUsageLabel = "Extra usage"

// Which usage windows may block an account. Claude answers with plan
// windows (the 5-hour session "5h", the weekly "7d", a per-model weekly
// such as "7d_oi") and, when Extra usage is on, an "overage" window:
// the pay-as-you-go spend beyond the plan, monthly. Only a plan window
// at its cap or refused stops Claude answering; Extra usage used up
// does not, and neither does a window kind agx does not know.
//
// Regression: a teammate's pool skipped a member whose 5h, weekly and
// Fable windows were all 0% allowed because its overage window was 100%
// rejected (until 1 Jan): agx made that "limit-reached", so sessions
// piled onto the busier members and hit 429s (reported on v0.4.25).

// Window ids of a Claude probe answer, as its headers name them.
const (
	winSession = "5h"
	winWeek    = "7d"
	winModel   = "7d_oi"
	winOverage = "overage"
	// winFutureScoped and winFutureFlat stand for window kinds agx does
	// not know yet: a scoped 30-day window and one with no length.
	winFutureScoped = "30d_zz"
	winFutureFlat   = "credits"
)

// Window statuses the vendor sends.
const (
	stAllowed = "allowed"
	stWarning = "allowed_warning"
	stReject  = agentio.WindowRejected
)

// windowState is one window's answer: percent used and its -status.
type windowState struct {
	percent float64
	status  string
}

// windowStates is every answer a window takes in the tables: empty,
// half and full, each allowed, warned and refused.
func windowStates() []windowState {
	var out []windowState
	for _, p := range []float64{0, 50, 100} {
		for _, s := range []string{stAllowed, stWarning, stReject} {
			out = append(out, windowState{p, s})
		}
	}
	return out
}

// atCap is a window the vendor refuses or that is used up.
func (w windowState) atCap() bool { return w.percent >= percentFull || w.status == stReject }

// probeResets are the windows' resets in the probe answers.
func probeResets() map[string]time.Time {
	return map[string]time.Time{
		winSession: sessionReset, winWeek: weeklyReset, winModel: weeklyReset.Add(-24 * time.Hour),
		winOverage: overageReset, winFutureScoped: overageReset, winFutureFlat: overageReset,
	}
}

// claudeProbeHeaders is a probe answer shaped like Claude's: per window
// -utilization (a fraction), -reset (unix seconds) and -status, plus the
// headers that are not windows (overall status, fallback percentage,
// overage-disabled-reason, representative-claim).
func claudeProbeHeaders(ws map[string]windowState, claim string) http.Header {
	h := http.Header{}
	resets := probeResets()
	overall := stAllowed
	for id, st := range ws {
		base := "anthropic-ratelimit-unified-" + id
		h.Set(base+"-utilization", strconv.FormatFloat(st.percent/100, 'f', -1, 64))
		h.Set(base+"-reset", strconv.FormatInt(resets[id].Unix(), 10))
		h.Set(base+"-status", st.status)
		if id != winOverage && st.status == stReject {
			overall = stReject
		}
	}
	h.Set("anthropic-ratelimit-unified-status", overall)
	h.Set("anthropic-ratelimit-unified-fallback-percentage", "0.5")
	if st, ok := ws[winOverage]; ok && st.status == stReject {
		h.Set("anthropic-ratelimit-unified-overage-disabled-reason", "out_of_credits")
	}
	if claim != "" {
		h.Set("anthropic-ratelimit-unified-representative-claim", claim)
	}
	return h
}

// probedEntry is the cache entry a pool probe with model writes for u
// (as probeMember builds it).
func probedEntry(u agentio.Usage, model string) (UsageRow, login.UsageEntry) {
	var r UsageRow
	setUsage(&r, u, nil, SourceProbe)
	e := login.UsageEntry{Agent: string(claude.ID), Status: string(r.Status), ProbedAt: agenttest.FixedNow(), Model: modelKey(model)}
	for _, w := range r.Windows {
		e.Windows = append(e.Windows, login.UsageCacheWindow{Class: w.Class, Kind: w.Kind, Scope: w.Scope, Percent: w.Percent, ResetsAt: w.ResetsAt,
			ID: w.ID, Status: w.Status, Binding: w.Binding})
	}
	return r, e
}

// onePool is a pool of one own member whose caps are 100%: a member is
// blocked only by a window at its cap or refused.
func onePool() pool.Config {
	cfg := pool.New([]string{"alice"}, nil)
	cfg.OwnDefaults = pool.Caps{Short: pool.MaxPercent, Week: pool.MaxPercent}
	cfg.ShortUnavailableAt = pool.MaxPercent
	return cfg
}

// TestWindowBlockingProperty: for every combination of answers of the
// three plan windows (5h, weekly, per-model), Extra usage and window
// kinds agx does not know, the account is limit-reached only when a 5h
// or weekly window is full or refused, and the pool blocks the member
// only when a 5h, weekly or per-model window is; Extra usage and
// unknown windows never block and never count in what is left.
func TestWindowBlockingProperty(t *testing.T) {
	states := windowStates()
	cfg := onePool()
	checked := 0
	for _, s5 := range states {
		for _, s7 := range states {
			for _, sm := range states {
				for _, so := range states {
					for _, su := range states {
						ws := map[string]windowState{winSession: s5, winWeek: s7, winModel: sm, winOverage: so, winFutureScoped: su, winFutureFlat: su}
						claim := ""
						if so.status == stReject {
							claim = winOverage
						}
						u, err := claude.ParseProbeHeaders(claudeProbeHeaders(ws, claim))
						if err != nil {
							t.Fatal(err)
						}
						row, e := probedEntry(u, "fable")
						name := fmt.Sprintf("5h=%v 7d=%v oi=%v overage=%v unknown=%v", s5, s7, sm, so, su)
						wantLimit := s5.atCap() || s7.atCap()
						if (row.Status == StatusLimit) != wantLimit || (row.Status != StatusLimit && row.Status != StatusOK) {
							t.Fatalf("%s: status %s, want limit-reached=%v", name, row.Status, wantLimit)
						}
						finishRow(&row, time.UTC, agenttest.FixedNow())
						if wantLeft := percentFull - max(s5.percent, s7.percent, sm.percent); row.Left == nil || *row.Left != wantLeft {
							t.Fatalf("%s: left %v, want %v", name, fmtLeft(row.Left), wantLeft)
						}
						res, err := pool.Select(cfg, map[string]pool.Reading{"alice": readingOf(e, []string{"fable"})}, pool.Options{Now: agenttest.FixedNow()})
						if err != nil {
							t.Fatal(err)
						}
						wantBlocked := s5.atCap() || s7.atCap() || sm.atCap()
						if c := res.Candidates[0]; (c.State == pool.StateBlocked) != wantBlocked {
							t.Fatalf("%s: state %s %v, want blocked=%v", name, c.State, c.Reasons, wantBlocked)
						}
						checked++
					}
				}
			}
		}
	}
	t.Logf("%d combinations", checked)
}

// TestUsageEndpointExtraUsageNeverLimits: the usage endpoint's
// extra_usage block becomes an "Extra usage" window that never makes a
// row limit-reached nor counts in what is left; the session and weekly
// limits do.
func TestUsageEndpointExtraUsageNeverLimits(t *testing.T) {
	for _, session := range []float64{0, 50, 100} {
		for _, weekly := range []float64{0, 50, 100} {
			for _, extra := range []string{"", `null`, `{"is_enabled":false,"utilization":null}`, `{"is_enabled":true,"utilization":0}`, `{"is_enabled":true,"utilization":100}`} {
				body := fmt.Sprintf(`{"limits":[{"kind":"session","group":"session","percent":%g,"resets_at":%q},{"kind":"weekly_all","group":"weekly","percent":%g,"resets_at":%q}]`,
					session, sessionReset.Format(time.RFC3339), weekly, weeklyReset.Format(time.RFC3339))
				if extra != "" {
					body += `,"extra_usage":` + extra
				}
				u, err := claude.ParseUsage([]byte(body + "}"))
				if err != nil {
					t.Fatal(err)
				}
				var r UsageRow
				setUsage(&r, u.Usage, nil, SourceLive)
				finishRow(&r, time.UTC, agenttest.FixedNow())
				name := fmt.Sprintf("session %g weekly %g extra %s", session, weekly, extra)
				if want := session >= percentFull || weekly >= percentFull; (r.Status == StatusLimit) != want {
					t.Errorf("%s: status %s", name, r.Status)
				}
				if r.Left == nil || *r.Left != percentFull-max(session, weekly) {
					t.Errorf("%s: left %s", name, fmtLeft(r.Left))
				}
			}
		}
	}
}

// fmtLeft prints what is left, or "none".
func fmtLeft(l *float64) string {
	if l == nil {
		return "none"
	}
	return strconv.FormatFloat(*l, 'f', -1, 64)
}

// TestProbeOverageLabelledExtraUsage: the probe's overage window shows
// as "Extra usage", with its percent, status and reset kept.
func TestProbeOverageLabelledExtraUsage(t *testing.T) {
	u, err := claude.ParseProbeHeaders(claudeProbeHeaders(map[string]windowState{
		winSession: {0, stAllowed}, winWeek: {0, stAllowed}, winOverage: {100, stReject},
	}, winOverage))
	if err != nil {
		t.Fatal(err)
	}
	r, _ := probedEntry(u, "")
	w := r.Windows[len(r.Windows)-1]
	if w.Label != extraUsageLabel || w.Kind != agentio.WindowExtra.String() || w.ID != winOverage || w.Percent != 100 || w.Status != stReject || w.ResetsAt == nil || !w.ResetsAt.Equal(overageReset) {
		t.Errorf("overage window %+v", w)
	}
}

// overageReport is the report's member: every plan window 0% allowed
// (5h, weekly, Fable), Extra usage 100% rejected until 1 Jan.
func overageReport() account {
	zero, full := 0.0, 100.0
	return account{session: 0, weekly: 0, fable: &zero, sessionStatus: stAllowed, weeklyStatus: stAllowed,
		overage: &full, overageStatus: stReject}
}

// overagePool is poolMachine with alice as the report's member and the
// other members blocked (bob over his weekly cap, carol and derek at
// 5h 100%), so the only usable member is the one agx used to skip.
func overagePool(t *testing.T) (*machine, *fakeVendor) {
	t.Helper()
	return poolMachine(t, map[string]account{
		tokPersonal: overageReport(),
		tokWork:     {session: 5, weekly: 99},
		tokCarol:    {session: 100, weekly: 10},
		tokDave:     {session: 100, weekly: 10},
	})
}

// TestPoolPicksMemberWithExtraUsageUsedUp is the report as a test: the
// member's probe answers 5h, 7d and 7d_oi at 0% allowed and overage at
// 100% rejected; its status is ok and pool pick picks it.
func TestPoolPicksMemberWithExtraUsageUsedUp(t *testing.T) {
	m, _ := overagePool(t)
	rep, err := m.app(t).PoolPick(context.Background(), PoolPickOptions{ID: "auto", Model: "fable"}, TimeOptions{})
	if err != nil {
		t.Fatalf("pool pick: %v", err)
	}
	alice := candidateNamed(t, rep, "alice")
	if rep.Selected == nil || rep.Selected.Name != "alice" || alice.Status != string(StatusOK) || alice.State != pool.StateReady {
		t.Fatalf("selected %+v, alice %+v", rep.Selected, alice)
	}
}

// TestUsageMemberWithExtraUsageUsedUp: agx usage shows the report's
// login ok with 100% left and an "Extra usage" window at 100%; the
// home reading (usage endpoint, extra_usage at 100) is ok too.
func TestUsageMemberWithExtraUsageUsedUp(t *testing.T) {
	m, _ := overagePool(t)
	rep, err := m.app(t).Usage(context.Background(), UsageOptions{Logins: []string{"alice"}})
	if err != nil {
		t.Fatal(err)
	}
	r := rep.Rows[0]
	if r.Status != StatusOK || r.Left == nil || *r.Left != 100 {
		t.Fatalf("alice %+v", r)
	}
	found := false
	for _, w := range r.Windows {
		found = found || (w.Label == extraUsageLabel && w.Kind == agentio.WindowExtra.String() && w.Percent == 100 && w.Status == stReject)
	}
	if !found {
		t.Errorf("no Extra usage window in %+v", r.Windows)
	}
	rep, err = m.app(t).Usage(context.Background(), UsageOptions{Profiles: []string{"personal"}})
	if err != nil {
		t.Fatal(err)
	}
	if h := rep.Rows[0]; h.Status != StatusOK || h.Left == nil || *h.Left != 100 || !strings.Contains(fmt.Sprint(h.Windows), extraUsageLabel) {
		t.Errorf("home %+v", h)
	}
}

// TestPoolOldCacheWithExtraUsageLimit: a cache entry an older agx wrote
// as limit-reached only because of its overage window is read again by
// its windows, so a --cached pick takes the member at once instead of
// waiting for the entry to age out.
func TestPoolOldCacheWithExtraUsageLimit(t *testing.T) {
	m, fv := overagePool(t)
	a := m.app(t)
	old := okEntry(0, 0, weeklyReset)
	old.Status = string(StatusLimit)
	old.Windows = append(old.Windows, login.UsageCacheWindow{Class: agentio.WindowUnknown.String(), Percent: 100, ResetsAt: &overageReset, ID: winOverage, Status: stReject, Binding: true})
	blocked := okEntry(100, 10, weeklyReset)
	blocked.Status = string(StatusLimit)
	writeCache(t, a, time.Minute, map[string]login.UsageEntry{"alice": old, "bob": okEntry(5, 99, weeklyReset), "carol": blocked, "derek": blocked})
	rep, err := a.PoolPick(context.Background(), PoolPickOptions{ID: "auto", Cached: true}, TimeOptions{})
	if err != nil || rep.Selected == nil || rep.Selected.Name != "alice" {
		t.Fatalf("cached pick %+v %v", rep.Selected, err)
	}
	if n := fv.count("/v1/messages"); n != 0 {
		t.Errorf("cached pick probed %d times", n)
	}
}

// TestAutoPickIgnoresExtraUsage: --profile auto / a home pick scores a
// candidate by its plan windows only: Extra usage at 100% neither
// raises its score nor skips it; a plan window full or refused skips it.
func TestAutoPickIgnoresExtraUsage(t *testing.T) {
	for _, c := range []struct {
		name    string
		session float64
		weekly  float64
		extra   string
		score   float64
		ok      bool
	}{
		{"extra used up", 10, 30, `{"is_enabled":true,"utilization":100}`, 30, true},
		{"no extra", 10, 30, `null`, 30, true},
		{"week full", 10, 100, `{"is_enabled":true,"utilization":0}`, 100, false},
		{"session full, extra used up", 100, 30, `{"is_enabled":true,"utilization":100}`, 100, false},
	} {
		body := fmt.Sprintf(`{"limits":[{"kind":"session","group":"session","percent":%g,"resets_at":%q},{"kind":"weekly_all","group":"weekly","percent":%g,"resets_at":%q}],"extra_usage":%s}`,
			c.session, sessionReset.Format(time.RFC3339), c.weekly, weeklyReset.Format(time.RFC3339), c.extra)
		u, err := claude.ParseUsage([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		score, ok, reason := headroom{}.Score(pick.Candidate{Usage: u.Usage})
		if score != c.score || ok != c.ok || (!ok && !strings.HasPrefix(reason, "rate-limited")) {
			t.Errorf("%s: score %g ok %v %q", c.name, score, ok, reason)
		}
	}
}

// TestExtraKindNeverBlocks: agx takes agentio's marking of Extra usage
// (Window.Kind WindowExtra), not only the window's length: an Extra
// usage window with a plan-like length (a week) used up and refused
// still leaves the row ok, LEFT on the plan windows, the auto-pick score
// on the plan windows, and a cache entry carrying it usable; a cache
// entry an older agx wrote without a kind reads as plan.
func TestExtraKindNeverBlocks(t *testing.T) {
	week := 7 * 24 * time.Hour
	u := agentio.Usage{Agent: claude.ID, Billing: agentio.BillingSubscription, Windows: []agentio.Window{
		{Length: 5 * time.Hour, Label: "Current session", Percent: 20, ResetsAt: &sessionReset, Status: stAllowed},
		{Length: week, Label: extraUsageLabel, Percent: 100, ResetsAt: &overageReset, Status: stReject, Kind: agentio.WindowExtra},
	}}
	r, e := probedEntry(u, "")
	finishRow(&r, time.UTC, agenttest.FixedNow())
	if r.Status != StatusOK || r.Left == nil || *r.Left != 80 || r.Windows[1].Kind != agentio.WindowExtra.String() || r.Windows[0].Kind != agentio.WindowPlan.String() {
		t.Errorf("row %s left %s windows %+v", r.Status, fmtLeft(r.Left), r.Windows)
	}
	if score, ok, reason := (headroom{}).Score(pick.Candidate{Usage: u}); score != 20 || !ok {
		t.Errorf("auto-pick score %g ok %v %q", score, ok, reason)
	}
	if got := cachedStatus(e); got != string(StatusOK) {
		t.Errorf("cached status %s, want ok", got)
	}
	e.Windows[1].Kind = ""
	if got := cachedStatus(e); got != string(StatusLimit) {
		t.Errorf("kindless cached week at 100%% rejected: %s, want %s (read as plan)", got, StatusLimit)
	}
}
