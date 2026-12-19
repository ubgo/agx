package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ubgo/agentio"

	"github.com/ubgo/agx/config"
	"github.com/ubgo/agx/internal/agents"
	"github.com/ubgo/agx/internal/apperr"
	"github.com/ubgo/agx/internal/report"
	"github.com/ubgo/agx/internal/run"
	"github.com/ubgo/agx/live"
	"github.com/ubgo/agx/login"
	"github.com/ubgo/agx/pool"
)

// Login pools (kind "pool", docs/guides/login-pool.md): an optional
// login with no value of its own whose key, each time it is asked for,
// is the token of one member login. Who decides, first match wins: a
// one-run force (--pool-force), the pool's force, the pool's picker
// command, the built-in rules (package pool). The usage comes from one
// probe per member (cost Q), shared by every agx process through the
// login-usage cache and reused while it is younger than the pool's
// usage_max_age, so a dozen sessions asking for a key every minute still
// probe each member about once a minute.

// WarnPool is the warning code of every login-pool note: a forced pick,
// a probe that fell back to the cache, a picker that failed, a cache that
// could not be read or written.
const WarnPool = "pool"

// Usage sources, as the report prints them. sourceLive is the selector's
// own wording, which the report keeps line for line.
const (
	sourceLive  = "live agx result"
	sourceCache = "cache"
	sourceNone  = "no reading"
)

// Who picked the member (PoolSelection.PickedBy).
const (
	// PickedByRules is the built-in rules (package pool).
	PickedByRules = "rules"
	// PickedByForce is a force: --pool-force or the pool's force.
	PickedByForce = "force"
	// PickedByPicker is the pool's picker command.
	PickedByPicker = "picker"
	// PickedByOnly is a pin (--pool-only): its one member, caps enforced.
	PickedByOnly = "only"
)

// Force sources (PoolSelection.ForcedBy).
const (
	// ForcedByFlag is a one-run --pool-force (pool pick, login token, or
	// a launch whose run keeps it in live.jsonc).
	ForcedByFlag = "--pool-force"
	// ForcedByConfig is the pool's "force" key.
	ForcedByConfig = "config"
)

// envPoolName tells a picker command which pool it picks for.
const envPoolName = "AGX_POOL"

// PickerInputVersion is the version of the JSON a picker reads.
const PickerInputVersion = 1

// PoolPickOptions are agx pool pick's flags (agx credential and login
// token set Force from their own flag or the run).
type PoolPickOptions struct {
	// ID is the pool login.
	ID string
	// Cached reads the login-usage cache only: no probe, any age.
	Cached bool
	// MaxAge overrides the pool's usage_max_age when MaxAgeSet (0 =
	// always probe).
	MaxAge    time.Duration
	MaxAgeSet bool
	// Force picks this member for this one call, over every rule, the
	// pool's force and its picker.
	Force string
	// Only pins this call to one member with the pool's rules still
	// applied to it (--pool-only): no other member, no force, no picker.
	Only PoolOnly
	// Now replaces the clock (--now, for reading old caches); zero = now.
	Now time.Time
	// Model is the model the session uses, which the members are probed
	// with (pool_models.go): agx pool pick --model, or the run's recorded
	// model; "" = the pool's probe_models, else the agent's default.
	Model string
	// RunID is the live run asking for a key (agx credential); "" for a
	// pick outside a run. Sticky keeps that run on its member, and
	// max_sessions counts the other runs on each member.
	RunID string
}

// PoolSelection is the member to use and why.
type PoolSelection struct {
	Name  string     `json:"name"`
	Group pool.Group `json:"group"`
	// Forced is true for a force; ForcedBy says which.
	Forced   bool   `json:"forced"`
	ForcedBy string `json:"forced_by,omitempty"`
	// Only is true for a pin (--pool-only): the one member, caps enforced.
	Only bool `json:"only,omitempty"`
	// PickedBy is rules, force, picker or only.
	PickedBy string `json:"picked_by"`
	// Sticky is true when the run stayed on its member.
	Sticky bool `json:"sticky,omitempty"`
	// Sessions is how many other live runs use the member.
	Sessions int `json:"sessions"`
	// Reason is one sentence: what chose it.
	Reason string `json:"reason"`
	// Warnings are the rules a forced or picker-chosen member breaks.
	Warnings       []string   `json:"warnings"`
	WeeklyResetsAt *time.Time `json:"weekly_resets_at"`
	RoomPercent    *float64   `json:"room_percent"`
}

// PoolCandidate is one member in the report, in the selector's --json
// shape (snake_case, as every agx envelope).
type PoolCandidate struct {
	Name     string     `json:"name"`
	Group    pool.Group `json:"group"`
	State    pool.State `json:"state"`
	Rank     *int       `json:"rank"`
	Eligible bool       `json:"eligible"`
	Enabled  bool       `json:"enabled"`
	// Status is the reading's status, or "missing".
	Status         string     `json:"status"`
	Account        string     `json:"account"`
	Short          *float64   `json:"short"`
	Week           *float64   `json:"week"`
	WeeklyResetsAt *time.Time `json:"weekly_resets_at"`
	// HoursToReset is the time to the weekly reset in hours (one decimal;
	// negative = passed); nil when unknown.
	HoursToReset *float64  `json:"hours_to_reset"`
	RoomPercent  *float64  `json:"room_percent"`
	Caps         pool.Caps `json:"caps"`
	// CapsSource says where each cap comes from: member, group, pool
	// (defaults), default, schedule or override (timed_caps says which
	// and until when).
	CapsSource CapSources `json:"caps_source"`
	// WeekCapConfigured is the configured weekly cap when caps.week is
	// relaxed above it near the reset; nil otherwise.
	WeekCapConfigured *float64 `json:"week_cap_configured,omitempty"`
	// RoomAtResetPercent is the room before the reset, up to the weekly
	// cap reached there (above room_percent while the cap will still
	// rise), for the window that leaves the least; omitted when it equals
	// room_percent or the reset is unknown.
	RoomAtResetPercent *float64 `json:"room_at_reset_percent,omitempty"`
	// NeedsPercentPerHour is that room ÷ hours to that reset: the rate
	// needed to use it all ("needs X%/h"); UrgencyPercentPerHour is it
	// times the member's capacity, the urgency order's key. Both nil when
	// unknown; a rate above 0 is at least 0.01.
	NeedsPercentPerHour   *float64 `json:"needs_percent_per_hour,omitempty"`
	UrgencyPercentPerHour *float64 `json:"urgency_percent_per_hour,omitempty"`
	// Deadline is true when the member is usable and its reset is
	// within the pool's deadline_window with at least deadline_min_room
	// of room: it goes before the members of its list (ready, or
	// waiting) ranked by urgency, soonest reset first.
	Deadline bool `json:"deadline,omitempty"`
	// Scoped are the member's per-model windows of the probe models,
	// each an extra weekly cap ([] = none).
	Scoped []pool.ScopedState `json:"scoped"`
	// TimedCaps are the caps a schedule or an override sets now, each
	// with its kind, schedule name and end; omitted = none.
	TimedCaps *pool.TimedCaps `json:"timed_caps,omitempty"`
	// ExpiredOverride is the end of the member's override when it has
	// ended (it is ignored; agx pool prune removes it).
	ExpiredOverride *time.Time `json:"expired_override,omitempty"`
	// Sessions is how many other live runs use the member.
	Sessions int      `json:"sessions"`
	Reasons  []string `json:"reasons"`
	Notes    []string `json:"notes"`
	// Source is "live agx result", "cache" or "no reading"; AgeSeconds
	// is a cached reading's age.
	Source     string   `json:"source"`
	AgeSeconds *float64 `json:"age_seconds"`
}

// CapSources are where a member's 5-hour and weekly caps come from.
type CapSources struct {
	Short string `json:"short"`
	Week  string `json:"week"`
}

// PoolReport is agx pool pick's result.
type PoolReport struct {
	Pool  string `json:"pool"`
	Agent string `json:"agent"`
	// Order is how the pool ranked its members: urgency or deadline.
	Order pool.Order `json:"order"`
	// Settings are the rule values in effect, each with its source.
	Settings []PoolSetting `json:"settings"`
	// ProbeModels are the models the members were probed with and whose
	// per-model windows apply ([] = the agent's default probe model);
	// ProbeModelsSource says why (pool_models.go).
	ProbeModels       []string `json:"probe_models"`
	ProbeModelsSource string   `json:"probe_models_source"`
	// Selected is nil when no member is usable.
	Selected *PoolSelection `json:"selected"`
	// Source sums up where the usage came from: "live agx result",
	// "cache (25s old)", "live agx result 2, cache 4 (up to 25s old)".
	Source             string          `json:"source"`
	Now                time.Time       `json:"now"`
	ShortUnavailableAt float64         `json:"short_unavailable_at_percent"`
	BorrowWindowHours  float64         `json:"shared_borrow_window_hours"`
	Warnings           []string        `json:"warnings"`
	Candidates         []PoolCandidate `json:"candidates"`
	// View is how the human report writes reset times.
	View TimeView `json:"-"`
	// Detected is the kind detected in the handed-out member's token
	// (poolMemberToken only); "" otherwise.
	Detected string `json:"-"`
}

// perUseNotProbed is the cached reason of a member skipped as a per-use
// API key: it was resolved but never probed.
const perUseNotProbed = "token is an API key (billed per use); not probed"

// warn adds one warning.
func (r *PoolReport) warn(msg string) { r.Warnings = append(r.Warnings, msg) }

// StderrWarnings are the report's warnings, and each rule a forced or
// picker-chosen member breaks, as stderr notes (login token, credential).
func (r PoolReport) StderrWarnings() []report.Warning {
	out := make([]report.Warning, 0, len(r.Warnings))
	if s := r.Selected; s != nil {
		verb := "forced " + s.Name
		if s.PickedBy == PickedByPicker {
			verb = "picker chose " + s.Name
		}
		for _, w := range s.Warnings {
			out = append(out, report.Warning{Code: WarnPool, Message: verb + ": " + w})
		}
	}
	for _, w := range r.Warnings {
		out = append(out, report.Warning{Code: WarnPool, Message: w})
	}
	return out
}

// PoolPick runs a pool's selection and returns the report (agx pool
// pick). Cost Q unless Cached: members whose cached reading is older than
// the max age are probed once. No member usable is a failure with code
// auto-pick (exit 1), the report still returned.
func (a *App) PoolPick(ctx context.Context, o PoolPickOptions, to TimeOptions) (PoolReport, error) {
	if err := checkTimeOptions(to); err != nil {
		return PoolReport{}, err
	}
	if o.MaxAgeSet && o.MaxAge < 0 {
		return PoolReport{}, apperr.Usage(fmt.Sprintf("--max-age %s is negative; 0 probes every member", o.MaxAge))
	}
	cfg, lg, err := a.namedLogin(o.ID)
	if err != nil {
		return PoolReport{}, err
	}
	if lg.Kind != config.KindPool {
		return PoolReport{}, apperr.Usage(a.notAPool(poolCmdPick, o.ID, lg)).WithHint(poolListHint)
	}
	view, err := a.timeView(cfg.Config, to)
	if err != nil {
		return PoolReport{}, err
	}
	rep, err := a.poolPick(ctx, o.ID, lg, o)
	rep.View = view
	if !o.Now.IsZero() {
		rep.View.Now = o.Now
	}
	_ = a.poolLog(lg, poolModePick, rep, err)
	return rep, err
}

// The agx pool subcommands, as a refusal names them ("pool show is for
// pool logins").
const (
	poolCmdPick = "pick"
	poolCmdShow = "show"
)

// poolListHint is the hint of a refused pool command: the pools there are.
const poolListHint = "agx pool list"

// notAPool says agx pool CMD is for pool logins, which agents can have
// one (from the registry's capabilities, never a fixed name), and why
// this login's own agents cannot when they cannot.
func (a *App) notAPool(cmd, name string, lg config.Login) string {
	var can []string
	if reg, err := a.Registry(); err == nil {
		for _, id := range reg.IDs() {
			if agents.PoolReason(id) == "" {
				can = append(can, string(id))
			}
		}
	}
	msg := fmt.Sprintf("pool %s is for pool logins; login %s is %s. Pools serve %s today", cmd, name, lg.Kind, strings.Join(can, ", "))
	var why []string
	for _, id := range lg.Agents {
		if r := agents.PoolReason(id); r != "" {
			why = append(why, string(id)+": "+r)
		}
	}
	if len(why) > 0 {
		msg += " (" + strings.Join(why, "; ") + ")"
	}
	return msg
}

// poolPick reads the members' usage and decides. The error is nil only
// when a member was selected.
func (a *App) poolPick(ctx context.Context, name string, lg config.Login, o PoolPickOptions) (PoolReport, error) {
	rep := PoolReport{Pool: name, Warnings: []string{}, Candidates: []PoolCandidate{}, Settings: []PoolSetting{}, ProbeModels: []string{}}
	if lg.Pool == nil || len(lg.Agents) != 1 {
		return rep, apperr.Failure(apperr.CodeConfig, "login "+name+" is a pool without a pool block or one agent (agx config check)")
	}
	rules, err := lg.Pool.Rules()
	if err != nil {
		return rep, apperr.Failure(apperr.CodeConfig, "login "+name+": "+err.Error())
	}
	maxAge, _ := lg.Pool.MaxAge() // Rules checked it
	if o.MaxAgeSet {
		maxAge = o.MaxAge
	}
	cfg, err := a.Config()
	if err != nil {
		return rep, err
	}
	ag, err := a.loginAgent(lg.Agents[0])
	if err != nil {
		return rep, err
	}
	now := o.Now
	if now.IsZero() {
		now = a.Now()
	}
	// The caps in effect now: schedules and overrides folded in, so the
	// --pool-only check, the picker's input and its warnings read them.
	rules = rules.At(now)
	rep.Agent, rep.Now, rep.ShortUnavailableAt = string(ag.ID()), now, rules.ShortUnavailableAt
	rep.BorrowWindowHours = rules.BorrowWindow.Hours()
	rep.Order = rules.Rules().Order
	rep.Settings = poolRuleSettings(*lg.Pool)

	if err := checkPoolOnly(name, lg.Pool, rules, o.Only, o.Force, false); err != nil {
		// A refused flag is not a pick: no report to print.
		return PoolReport{}, err
	}
	force, forcedBy := o.Force, ForcedByFlag
	if force == "" && o.Only.Member == "" {
		// A pin outranks the pool's standing force: the force would
		// ignore the very caps the pin keeps.
		force, forcedBy = rules.Force, ForcedByConfig
	}
	if force != "" {
		if err := a.checkForce(cfg.Config, force, ag.ID()); err != nil {
			return rep, err
		}
	}
	read := []string{}
	for _, m := range lg.Pool.Members() {
		pinnedOut := o.Only.Member != "" && m != o.Only.Member
		if (rules.Enabled(m) || m == force) && !pinnedOut {
			read = append(read, m)
		}
	}
	if force != "" && !slices.Contains(read, force) {
		read = append(read, force)
	}

	if o.Model == "" && o.RunID != "" {
		if st, err := live.Read(run.Dir(a.paths.Runs, o.RunID)); err == nil {
			o.Model = st.Model
		}
	}
	models, modelsSrc := a.poolModels(cfg.Config, lg.Pool, ag, o)
	rep.ProbeModels, rep.ProbeModelsSource = nonNil(models), modelsSrc
	cache, cerr := login.ReadUsageCache(a.paths)
	if cerr != nil {
		rep.warn("login-usage cache: " + cerr.Error())
	}
	entries, sources, err := a.poolReadings(ctx, cfg.Config, ag, read, models, cache, maxAge, o.Cached, now, rep.warn)
	if err != nil {
		return rep, err
	}
	readings := map[string]pool.Reading{}
	for m, e := range entries {
		readings[m] = readingOf(e, models)
		readings[m] = withPerUse(readings[m], cfg.Config.Logins[m], e)
	}
	sel := pool.Options{Now: now, Force: o.Force, Only: o.Only.Member, OnlyCaps: o.Only.Caps}
	if rules.MaxSessions > 0 || rules.Sticky {
		sel.Load, sel.Current, sel.CurrentAhead = a.poolLoad(ctx, name, lg, o.RunID, now, rep.warn)
	}
	res, err := pool.Select(rules, readings, sel)
	if errors.Is(err, pool.ErrForcedMissing) {
		return rep, apperr.Failure(apperr.CodeNotFound, fmt.Sprintf("forced login %s has no usage reading (run without --cached)", force))
	}
	if err != nil {
		return rep, apperr.Wrap(err, apperr.CodeAutoPick, apperr.ClassFailure, err.Error())
	}
	for _, c := range res.Candidates {
		pc := candidateOf(c, cfg.Config.Logins[c.Name].Account, sources[c.Name])
		_, pc.CapsSource.Short, _ = memberValue(*lg.Pool, c.Name, c.Group, memberShort)
		_, pc.CapsSource.Week, _ = memberValue(*lg.Pool, c.Name, c.Group, memberWeek)
		timedSources(&pc)
		if c.Name == o.Only.Member && o.Only.Caps.Short != nil {
			pc.CapsSource.Short = flagPoolOnlyShort
		}
		if c.Name == o.Only.Member && o.Only.Caps.Week != nil {
			pc.CapsSource.Week = flagPoolOnlyWeek
		}
		rep.Candidates = append(rep.Candidates, pc)
	}
	rep.Source = sourceSummary(sources)
	switch s := res.Selected; {
	case s != nil && s.Forced:
		rep.Selected = selectionOf(s, PickedByForce)
		rep.Selected.ForcedBy = forcedBy
	case lg.Pool.Picker != nil && o.Only.Member == "":
		// A pin is not the picker's to change: it keeps one member.
		rep.Selected = a.runPicker(ctx, name, lg, rules, readings, res, &rep)
	case s != nil && s.Only:
		rep.Selected = selectionOf(s, PickedByOnly)
	case s != nil:
		rep.Selected = selectionOf(s, PickedByRules)
	}
	if rep.Selected == nil && o.Only.Member != "" {
		return rep, onlyFailure(o.Only.Member, res)
	}
	if rep.Selected == nil {
		parts := make([]string, 0, len(res.Candidates))
		for _, c := range res.Candidates {
			parts = append(parts, c.Name+" ("+strings.Join(c.Reasons, "; ")+")")
		}
		return rep, apperr.Failure(apperr.CodeAutoPick, "pool "+name+": no member is usable: "+strings.Join(parts, ", ")).
			WithHint("agx pool pick --id " + name + " --pool-force NAME")
	}
	return rep, nil
}

// checkForce refuses a force that names no token login of the pool's
// agent: there would be no token to hand out.
func (a *App) checkForce(c config.Config, force string, agent agentio.ID) error {
	if _, err := liveLogin(c, force, string(agent)); err != nil {
		return err
	}
	if c.Logins[force].Kind == config.KindPool {
		return apperr.Usage(fmt.Sprintf("forced login %s is a pool; force a token login", force))
	}
	return nil
}

// selectionOf copies the rules' selection.
func selectionOf(s *pool.Selection, by string) *PoolSelection {
	return &PoolSelection{Name: s.Name, Group: s.Group, Forced: s.Forced, Only: s.Only, PickedBy: by, Reason: s.Reason,
		Sticky: s.Sticky, Sessions: s.Load,
		Warnings: append([]string{}, s.Warnings...), WeeklyResetsAt: s.WeeklyResetsAt, RoomPercent: s.Room}
}

// candidateOf is one member in the report shape.
func candidateOf(c pool.Candidate, account string, src memberSource) PoolCandidate {
	pc := PoolCandidate{
		Name: c.Name, Group: c.Group, State: c.State, Eligible: c.Eligible, Enabled: c.Enabled, Status: c.Status,
		Account: account, Short: c.Short, Week: c.Week, WeeklyResetsAt: c.WeeklyResetsAt, RoomPercent: c.Room,
		Caps: c.Caps, Reasons: c.Reasons, Notes: c.Notes, Source: sourceNone,
		WeekCapConfigured: c.WeekCapConfigured, UrgencyPercentPerHour: c.Urgency, Sessions: c.Load, Scoped: c.Scoped,
		RoomAtResetPercent: c.RoomAtReset, NeedsPercentPerHour: c.NeedsPerHour, Deadline: c.Deadline,
		TimedCaps: c.Timed, ExpiredOverride: c.ExpiredOverride,
	}
	if pc.Scoped == nil {
		pc.Scoped = []pool.ScopedState{}
	}
	if c.Rank > 0 {
		r := c.Rank
		pc.Rank = &r
	}
	if c.UntilReset != nil {
		h := math.Round(c.UntilReset.Hours()*10) / 10
		pc.HoursToReset = &h
	}
	if src.label != "" {
		pc.Source = src.label
		if src.label == sourceCache {
			s := math.Round(src.age.Seconds())
			pc.AgeSeconds = &s
		}
	}
	return pc
}

// timedSources names a schedule or an override as the source of the
// caps it sets now (TimedCaps says which one and until when).
func timedSources(pc *PoolCandidate) {
	t := pc.TimedCaps
	if t == nil {
		return
	}
	if t.Short != nil {
		pc.CapsSource.Short = t.Short.Kind
	}
	if t.Week != nil {
		pc.CapsSource.Week = t.Week.Kind
	}
}

// pickerInput is what a picker command reads on stdin (version 1, docs:
// login-pool.md "Your own picker"). It holds no token.
type pickerInput struct {
	Version int    `json:"version"`
	Pool    string `json:"pool"`
	Agent   string `json:"agent"`
	Now     string `json:"now"`
	// Builtin is the member the built-in rules pick; null when none is
	// usable.
	Builtin *string         `json:"builtin"`
	Rules   pickerRules     `json:"rules"`
	Members []PoolCandidate `json:"members"`
}

// pickerRules are the pool's numbers, for a picker that wants them.
type pickerRules struct {
	SharedBorrowWindowHours   float64             `json:"shared_borrow_window_hours"`
	ShortUnavailableAtPercent float64             `json:"short_unavailable_at_percent"`
	Defaults                  pool.Caps           `json:"defaults"`
	Own                       []string            `json:"own"`
	Shared                    []string            `json:"shared"`
	Accounts                  map[string]pickCaps `json:"accounts"`
}

// pickCaps is one member's caps and enabled flag after defaults: the
// caps of its entry, group or the defaults, with any schedule or override
// that applies now, before the weekly relax and a schedule's
// week_before_reset, which depend on the member's reset (members[].caps
// are the caps in effect now, both included).
type pickCaps struct {
	Short   float64 `json:"short"`
	Week    float64 `json:"week"`
	Enabled bool    `json:"enabled"`
}

// runPicker asks the pool's picker command for the member. It reads the
// members and their usage as JSON on stdin and prints one login name. A
// picker that fails (no start, non-zero exit, timeout, no line or more
// than one, a name that is not a member) falls back to the built-in
// rules with a warning: a key request that fails stops Claude's session,
// so a broken picker must not take the session down with it.
func (a *App) runPicker(ctx context.Context, name string, lg config.Login, rules pool.Config, readings map[string]pool.Reading, res pool.Result, rep *PoolReport) *PoolSelection {
	builtin := func() *PoolSelection {
		if res.Selected == nil {
			return nil
		}
		return selectionOf(res.Selected, PickedByRules)
	}
	in := pickerInput{Version: PickerInputVersion, Pool: name, Agent: rep.Agent, Now: rep.Now.UTC().Format(time.RFC3339), Members: rep.Candidates,
		Rules: pickerRules{SharedBorrowWindowHours: rules.BorrowWindow.Hours(), ShortUnavailableAtPercent: rules.ShortUnavailableAt,
			Defaults: rules.Defaults, Own: append([]string{}, rules.Own...), Shared: append([]string{}, rules.Shared...), Accounts: map[string]pickCaps{}}}
	timed := rules.At(rep.Now)
	for _, m := range lg.Pool.Members() {
		caps := timed.CapsFor(m)
		in.Rules.Accounts[m] = pickCaps{Short: caps.Short, Week: caps.Week, Enabled: rules.Enabled(m)}
	}
	if res.Selected != nil {
		b := res.Selected.Name
		in.Builtin = &b
	}
	body, err := json.Marshal(in)
	if err != nil {
		rep.warn("picker: " + err.Error() + "; using the built-in rules")
		return builtin()
	}
	timeout, _ := lg.Pool.PickerTimeout() // Rules checked it
	env := append(append([]string{}, a.d.Host.Env...), envPoolName+"="+name)
	out, err := run.Filter(ctx, lg.Pool.Picker.Command, env, body, timeout)
	if err == nil {
		var choice string
		if choice, err = pickerChoice(out, lg.Pool.Members()); err == nil {
			rd, found := readings[choice]
			sel := &PoolSelection{Name: choice, Group: groupOf(lg.Pool, choice), PickedBy: PickedByPicker,
				Reason: "picked by the picker command (" + firstWord(lg.Pool.Picker.Command) + ")", Warnings: rules.Reasons(choice, rd, found, rep.Now)}
			for _, c := range rep.Candidates {
				if c.Name == choice {
					sel.WeeklyResetsAt, sel.RoomPercent = c.WeeklyResetsAt, c.RoomPercent
				}
			}
			return sel
		}
	}
	rep.warn("picker " + firstWord(lg.Pool.Picker.Command) + " failed (" + err.Error() + "); using the built-in rules")
	return builtin()
}

// pickerChoice is the one login name a picker printed, which must be a
// member: exactly one non-empty line, trimmed.
func pickerChoice(out string, members []string) (string, error) {
	var lines []string
	for _, l := range strings.Split(out, "\n") {
		if t := strings.TrimSpace(l); t != "" {
			lines = append(lines, t)
		}
	}
	switch {
	case len(lines) == 0:
		return "", errors.New("printed no login name")
	case len(lines) > 1:
		return "", fmt.Errorf("printed %d lines; print one login name", len(lines))
	case !slices.Contains(members, lines[0]):
		return "", fmt.Errorf("printed %q, which is not a member of the pool", trimTo(lines[0], maxEcho))
	}
	return lines[0], nil
}

// maxEcho bounds how much of a picker's output a warning repeats.
const maxEcho = 40

// trimTo cuts s to n bytes with "…".
func trimTo(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// groupOf is a member's group.
func groupOf(p *config.Pool, name string) pool.Group {
	if slices.Contains(p.Own, name) {
		return pool.GroupOwn
	}
	return pool.GroupShared
}

// memberSource is where one member's reading came from.
type memberSource struct {
	label string
	age   time.Duration
}

// poolReadings returns a usage entry per member in names: the cache when
// it is younger than maxAge for every model in models (or with cached,
// any age), else a probe per model it lacks (pool_models.go). Members
// are probed in parallel; a probe that fails for a passing reason
// (network, 429 without usage, an unexpected answer) falls back to the
// cached entry with a warning, and the new answers are written back.
func (a *App) poolReadings(ctx context.Context, c config.Config, ag agentio.Agent, names, models []string, cache login.UsageCache,
	maxAge time.Duration, cached bool, now time.Time, warn func(string)) (map[string]login.UsageEntry, map[string]memberSource, error) {
	entries := map[string]login.UsageEntry{}
	sources := map[string]memberSource{}
	fromCache := func(m string, e login.UsageEntry) {
		entries[m] = e
		sources[m] = memberSource{label: sourceCache, age: now.Sub(e.ProbedAt)}
	}
	keys := probeKeys(models)
	modelOf := map[string]string{}
	for i, k := range keys {
		modelOf[k] = k
		if len(models) > 0 {
			modelOf[k] = models[i]
		}
	}
	type job struct{ member, key string }
	var jobs []job
	for _, m := range names {
		e, ok := cache.Logins[m]
		ok = ok && e.Agent == string(ag.ID())
		switch {
		case cached && ok:
			fromCache(m, e)
			continue
		case cached:
			continue
		}
		var stale []string
		for _, k := range keys {
			if !ok || !freshFor(e, k, maxAge, now) {
				stale = append(stale, k)
			}
		}
		if len(stale) == 0 {
			fromCache(m, e)
			continue
		}
		for _, k := range stale {
			jobs = append(jobs, job{m, k})
		}
	}
	if len(jobs) == 0 {
		return entries, sources, nil
	}
	pr, ok := agentio.TokenProberOf(ag)
	if !ok {
		return nil, nil, apperr.Unsupported(fmt.Sprintf("%s cannot probe a login's usage (%s)", ag.ID(), usageUnsupportedReason(ag, agentio.CapTokenProber, reasonNoProbe)))
	}
	probed := make([]login.UsageEntry, len(jobs))
	notes := make([]string, len(jobs))
	var wg sync.WaitGroup
	for i, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			probed[i], notes[i] = a.probeMember(ctx, pr, ag, j.member, c.Logins[j.member], now, modelOf[j.key])
		}()
	}
	wg.Wait()
	if err := ctxErr(ctx); err != nil {
		return nil, nil, err
	}
	fresh := map[string]login.UsageEntry{}
	failed := map[string]bool{}
	for i, j := range jobs {
		e, m := probed[i], j.member
		if notes[i] != "" {
			warn(m + ": " + notes[i])
		}
		old, hasOld := cache.Logins[m]
		hasOld = hasOld && old.Agent == string(ag.ID())
		if passingFailure(RowStatus(e.Status)) {
			failed[m] = true
			if _, done := entries[m]; !done && hasOld {
				warn(fmt.Sprintf("probe of %s failed (%s); using its cached usage from %s ago", m, failureText(e), roundAge(now.Sub(old.ProbedAt))))
				fromCache(m, old)
			} else if !done {
				entries[m], sources[m] = e, memberSource{label: sourceLive}
			}
			continue
		}
		// A member probed with several models keeps every model's
		// windows: each answer is merged over the last.
		base, hasBase := fresh[m]
		if !hasBase {
			base, hasBase = old, hasOld
		}
		merged := e.WithModel(base, hasBase)
		fresh[m] = merged
		entries[m], sources[m] = merged, memberSource{label: sourceLive}
	}
	for m := range failed {
		if e, ok := fresh[m]; ok {
			// One model's probe answered: its entry stands.
			entries[m], sources[m] = e, memberSource{label: sourceLive}
		}
	}
	if len(fresh) > 0 {
		// A failed request is not an answer: caching it would block the
		// member until max age passes instead of asking again.
		if _, err := login.UpdateUsageCache(ctx, a.paths, fresh); err != nil {
			warn("login-usage cache not written: " + apperr.Text(err))
		}
	}
	return entries, sources, nil
}

// probeMember resolves one member's token and probes it once with model
// (cost Q, plus X for a reference that runs a command), returning the
// entry and a note when the probe fell back to the default model. The
// token is never kept.
func (a *App) probeMember(ctx context.Context, pr agentio.TokenProber, ag agentio.Agent, name string, lg config.Login, now time.Time, model string) (login.UsageEntry, string) {
	e := login.UsageEntry{Agent: string(ag.ID()), Account: lg.Account, ProbedAt: now, Windows: []login.UsageCacheWindow{}, Model: modelKey(model)}
	cred, err := login.Credential(ctx, a.exp.Brief(), a.paths, name, lg)
	if err != nil {
		e.Status, e.Reason = string(StatusSecret), apperr.As(err).Message
		return e, ""
	}
	d := login.DetectToken(cred.Token)
	e.Detected = string(d)
	if login.PerUseRefused(lg, d, false) {
		// Probing an API key spends money on the account that owns it,
		// for a member the rules will skip anyway.
		e.Status, e.Reason = string(StatusPerToken), perUseNotProbed
		return e, ""
	}
	rctx, cancel := context.WithTimeout(ctx, a.d.Timeout)
	defer cancel()
	u, note, err := probeWithModel(rctx, pr, cred, model)
	if note != "" {
		e.Model = ""
	}
	var r UsageRow
	setUsage(&r, u, err, SourceProbe)
	e.Status, e.Reason = string(r.Status), r.Reason
	for _, w := range r.Windows {
		e.Windows = append(e.Windows, login.UsageCacheWindow{Class: w.Class, Kind: w.Kind, Scope: w.Scope, Percent: w.Percent, ResetsAt: w.ResetsAt,
			ID: w.ID, Status: w.Status, Binding: w.Binding})
	}
	return e, note
}

// passingFailure is a probe failure that says nothing about the account
// (the request failed), so a cached answer is better than none.
func passingFailure(s RowStatus) bool {
	return s == StatusNetwork || s == StatusRateLimited || s == StatusError
}

// failureText is a failed entry's status and reason.
func failureText(e login.UsageEntry) string {
	if e.Reason == "" {
		return e.Status
	}
	return e.Status + ": " + e.Reason
}

// withPerUse marks a member whose cached token kind is an API key under a
// login declared oauth-token that does not allow it.
func withPerUse(r pool.Reading, lg config.Login, e login.UsageEntry) pool.Reading {
	r.PerUseKey = login.PerUseRefused(lg, login.Detected(e.Detected), false)
	return r
}

// sourceSummary is the report's one-line usage source.
func sourceSummary(sources map[string]memberSource) string {
	probes, caches := 0, 0
	var oldest time.Duration
	for _, s := range sources {
		if s.label == sourceLive {
			probes++
			continue
		}
		caches++
		oldest = max(oldest, s.age)
	}
	switch {
	case probes == 0 && caches == 0:
		return sourceNone
	case caches == 0:
		return sourceLive
	case probes == 0:
		return fmt.Sprintf("%s (%s old)", sourceCache, roundAge(oldest))
	}
	return fmt.Sprintf("%s %d, %s %d (up to %s old)", sourceLive, probes, sourceCache, caches, roundAge(oldest))
}

// roundAge renders an age to the second.
func roundAge(d time.Duration) string { return d.Round(time.Second).String() }

// Pool log modes: who asked for the key.
const (
	poolModeCredential = "credential"
	poolModeToken      = "token"
	poolModePick       = "pick"
)

// poolLog appends one line per pick to the pool's log when it sets one:
// time, mode, pool, pick (null when none), group, who picked, source, the
// picked member's usage in percent (5h, week and each per-model window)
// with the probe models, and the error's first words when it failed.
// Login names, numbers and agx's own words only, never a token. A write
// failure is a warning in the result.
func (a *App) poolLog(lg config.Login, mode string, rep PoolReport, pickErr error) []report.Warning {
	if lg.Pool == nil || lg.Pool.Log == "" {
		return nil
	}
	path := config.ExpandPath(lg.Pool.Log, a.d.Lookup, a.d.Host.UserHome)
	picked, group, by, forced := "null", "null", "null", false
	if s := rep.Selected; s != nil {
		picked, group, by, forced = quote(s.Name), quote(string(s.Group)), quote(s.PickedBy), s.Forced
	}
	line := fmt.Sprintf("%s mode=%s pool=%s picked=%s group=%s forced=%t by=%s source=%q",
		a.Now().UTC().Format(time.RFC3339), mode, quote(rep.Pool), picked, group, forced, by, rep.Source)
	if usage := pickedUsage(rep); usage != "" {
		line += " usage=" + quote(usage)
	}
	if len(rep.ProbeModels) > 0 {
		line += " models=" + quote(strings.Join(rep.ProbeModels, ","))
	}
	if pickErr != nil {
		line += " error=" + quote(trimTo(apperr.As(pickErr).Message, maxLogError))
	}
	if err := login.AppendPoolLog(path, line); err != nil {
		return []report.Warning{{Code: WarnPool, Message: "pool log " + a.tilde(path) + ": " + err.Error()}}
	}
	return nil
}

// pickedUsage is the picked member's usage for the log: "5h=12 week=40
// fable_week=33" (whole percents; a window the reading lacks is left
// out); "" with no pick.
func pickedUsage(rep PoolReport) string {
	if rep.Selected == nil {
		return ""
	}
	for _, c := range rep.Candidates {
		if c.Name != rep.Selected.Name {
			continue
		}
		var parts []string
		pct := func(label string, v *float64) {
			if v != nil {
				parts = append(parts, fmt.Sprintf("%s=%.0f", label, math.Round(*v)))
			}
		}
		pct("5h", c.Short)
		pct("week", c.Week)
		for _, w := range c.Scoped {
			pct(strings.ReplaceAll(w.Name, " ", "_"), w.Percent)
		}
		return strings.Join(parts, " ")
	}
	return ""
}

// maxLogError bounds the error text in a log line.
const maxLogError = 200

// quote is a JSON string (names may hold only safe runes, but the
// format stays parseable whatever they hold).
func quote(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// poolMemberToken picks a pool member and resolves its token (agx
// credential and agx login token), with a one-run force or pin. The
// report's warnings go to stderr.
//
// The member's token kind is detected as it is resolved: a member
// declared oauth-token whose token is an API key (billed per use) is
// never handed out unless its allow_api_key is set. When the cache did
// not know that yet (an entry from before detection), the kind is
// recorded there and the pool picks once more, now skipping it; a forced,
// pinned or picker-chosen member is refused instead.
func (a *App) poolMemberToken(ctx context.Context, name string, lg config.Login, mode, force string, only PoolOnly, runID string) (string, agentio.Token, PoolReport, error) {
	for attempt := 0; ; attempt++ {
		rep, err := a.poolPick(ctx, name, lg, PoolPickOptions{Force: force, Only: only, RunID: runID})
		if err != nil {
			a.logPoolInto(&rep, lg, mode, err)
			return "", agentio.Token{}, rep, err
		}
		cfg, err := a.Config()
		if err != nil {
			return "", agentio.Token{}, rep, err
		}
		member := rep.Selected.Name
		mlg := cfg.Config.Logins[member]
		cred, err := login.Credential(ctx, a.exp.Brief(), a.paths, member, mlg)
		if err == nil {
			d := login.DetectToken(cred.Token)
			learned := a.noteDetected(ctx, member, d)
			if login.PerUseRefused(mlg, d, false) {
				if learned && attempt == 0 && rep.Selected.PickedBy == PickedByRules {
					continue
				}
				err = login.CheckPerUse(member, mlg, d, false, false)
			}
			rep.Detected = string(d)
		}
		a.logPoolInto(&rep, lg, mode, err)
		if err != nil {
			return member, agentio.Token{}, rep, err
		}
		return member, cred.Token, rep, nil
	}
}

// noteDetected records member's detected token kind in its login-usage
// cache entry when the entry lacks it or says otherwise, and reports
// whether it changed. A write failure is dropped: the pick goes on with
// what it knows.
func (a *App) noteDetected(ctx context.Context, member string, d login.Detected) bool {
	cache, err := login.ReadUsageCache(a.paths)
	if err != nil {
		return false
	}
	e, ok := cache.Logins[member]
	if !ok || e.Detected == string(d) {
		return false
	}
	e.Detected = string(d)
	_, err = login.UpdateUsageCache(ctx, a.paths, map[string]login.UsageEntry{member: e})
	return err == nil
}

// logPoolInto logs one pick and keeps a log write failure as a warning.
func (a *App) logPoolInto(rep *PoolReport, lg config.Login, mode string, err error) {
	for _, w := range a.poolLog(lg, mode, *rep, err) {
		rep.warn(w.Message)
	}
}

// activeRunTTLs is how many key_ttls a run may go without asking for a
// key and still count as a session on its member: a busy run asks every
// key_ttl, an idle or ended one stops asking.
const activeRunTTLs = 2

// poolLoad reads the live runs of pool name (max_sessions, sticky): how many
// runs other than runID use each member now (they asked within
// activeRunTTLs key_ttls and their agent still runs), runID's own member, and how many of the runs
// on that member started before runID (run ids begin with their start
// time, so they compare in start order). A run folder that cannot be
// read is skipped; a runs folder that cannot be read is one warning and
// no load.
func (a *App) poolLoad(ctx context.Context, name string, lg config.Login, runID string, now time.Time, warn func(string)) (map[string]int, string, int) {
	folders, err := run.List(a.paths.Runs)
	if err != nil {
		warn("live runs: " + err.Error() + "; sessions per member not counted")
		return nil, "", 0
	}
	ttl, _ := lg.Pool.TTL() // Rules checked it
	members := lg.Pool.Members()
	type seat struct {
		id, member string
	}
	var seats []seat
	var recent []run.Folder
	current := ""
	for _, f := range folders {
		st, err := live.Read(f.Dir)
		if err != nil || st.Want() != name || !slices.Contains(members, st.InUse) {
			continue
		}
		if f.ID == runID {
			current = st.InUse
			continue
		}
		if now.Sub(st.InUseAt) <= activeRunTTLs*ttl {
			seats = append(seats, seat{f.ID, st.InUse})
			recent = append(recent, f)
		}
	}
	// A run that asked for a key a moment ago but has ended (a short
	// headless run) holds no session: count only runs whose agent still
	// runs (an unknown liveness counts, as before).
	lives := a.runsLiveness(ctx, recent)
	load := map[string]int{}
	ahead := 0
	for _, s := range seats {
		if lives[s.id].liveness == agentio.LivenessEnded {
			continue
		}
		load[s.member]++
		if s.member == current && s.id < runID {
			ahead++
		}
	}
	return load, current, ahead
}
