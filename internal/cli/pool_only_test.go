package cli_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ubgo/agx/internal/testkit"
)

// --pool-only through the real binary on the snapshot machine (cached
// usage, no probe): pool pick restricted to the pin, the dry run's pin
// and caps with their sources, the refusals, and whoami / live show of a
// pinned run. In the snapshot grace is usable (shared, week 26%), bob is
// at its limit, and ivan's week is 43% (cap 70%).

// TestPoolOnlyPickGoldens: the normal report restricted to the pin,
// plain and --json; a blocked pin prints the "none usable" line with its
// skip reasons and exits 1 with one stderr line.
func TestPoolOnlyPickGoldens(t *testing.T) {
	f := pickFixture(t)
	r := f.Run("pool", "pick", "--id", "auto", "--pool-only", "ivan", "--color", "never")
	if r.Code != 0 {
		t.Fatalf("exit %d: %s", r.Code, r.Stderr)
	}
	testkit.GoldenText(t, "pool-pick-only", r.Stdout)
	for _, want := range []string{"Use: ivan (shared)", "the only member of this run (--pool-only); its caps and the pool's rules still apply"} {
		if !strings.Contains(r.Stdout, want) {
			t.Errorf("missing %q:\n%s", want, r.Stdout)
		}
	}
	r = f.Run("pool", "pick", "--id", "auto", "--pool-only", "ivan", "--json")
	if r.Code != 0 {
		t.Fatalf("json exit %d: %s", r.Code, r.Stderr)
	}
	f.Golden(t, "pool-pick-only-json", r.Stdout)
	if r := f.Run("pool", "pick", "--id", "auto", "--pool-only", "ivan", "--json", "--field", "data.selected.picked_by"); strings.TrimSpace(r.Stdout) != "only" {
		t.Errorf("picked_by %q", r.Stdout)
	}

	r = f.Run("pool", "pick", "--id", "auto", "--pool-only", "ivan", "--pool-only-week", "43", "--color", "never")
	if r.Code != 1 {
		t.Fatalf("lowered cap: exit %d", r.Code)
	}
	testkit.GoldenText(t, "pool-pick-only-blocked", r.Stdout)
	if r.Stderr != "agx: ivan: week is 43% (cap 43%)\n" {
		t.Errorf("stderr %q, want one line", r.Stderr)
	}
	r = f.Run("pool", "pick", "--id", "auto", "--pool-only", "ivan", "--pool-only-week", "43", "--json")
	if r.Code != 1 {
		t.Fatalf("blocked json: exit %d", r.Code)
	}
	f.Golden(t, "pool-pick-only-blocked-json", r.Stdout)
}

// TestPoolOnlyRefusedFlags: --pool-only with --pool-force is a usage
// error on pool pick and login token (exit 2) and on a launch (exit 125,
// a launching command's code for agx's own errors), with nothing on
// stdout; so are a cap above the member's, a cap without --pool-only, a
// non-number and a non-member.
func TestPoolOnlyRefusedFlags(t *testing.T) {
	f := pickFixture(t)
	f.FakeAgent("claude")
	f.HomeDir(".claude")
	both := []string{"--pool-only", "ivan", "--pool-force", "bob"}
	for _, args := range [][]string{
		append([]string{"pool", "pick", "--id", "auto", "--cached"}, both...),
		append([]string{"run", "--login", "auto", "--dry-run"}, both...),
		append([]string{"new", "--login", "auto", "--dry-run"}, both...),
		append([]string{"login", "token", "--id", "auto"}, both...),
	} {
		r := f.Run(args...)
		want := 2
		if args[0] == "run" || args[0] == "new" {
			want = 125
		}
		if r.Code != want || r.Stdout != "" || !strings.Contains(r.Stderr, "--pool-only and --pool-force both choose the member") {
			t.Errorf("agx %s: exit %d %q %q", strings.Join(args, " "), r.Code, r.Stdout, r.Stderr)
		}
	}
	for _, c := range []struct {
		args []string
		msg  string
	}{
		{[]string{"--pool-only", "ivan", "--pool-only-week", "80"}, "--pool-only-week 80 is above ivan's week cap 70; it may only lower it"},
		{[]string{"--pool-only-short", "10"}, "add --pool-only NAME"},
		{[]string{"--pool-only", "ivan", "--pool-only-short", "high"}, `"high" is not a number`},
		{[]string{"--pool-only", "zoe"}, "zoe is not a member of pool auto"},
	} {
		r := f.Run(append([]string{"run", "--login", "auto", "--dry-run"}, c.args...)...)
		if r.Code != 125 || !strings.Contains(r.Stderr, c.msg) {
			t.Errorf("%v: exit %d %q", c.args, r.Code, r.Stderr)
		}
	}
}

// TestPoolOnlyDryRunGolden: the dry run shows the pin with its source,
// the member's effective caps with theirs, and the pick from the cache.
// The golden holds the pool decisions of --json (the text table wraps
// by the length of the temporary paths); the text is checked by line.
func TestPoolOnlyDryRunGolden(t *testing.T) {
	f := pickFixture(t)
	f.FakeAgent("claude")
	f.HomeDir(".claude")
	args := []string{"run", "--login", "auto", "--pool-only", "ivan", "--pool-only-week", "60", "--dry-run"}
	r := f.Run(append(args, "--json")...)
	if r.Code != 0 {
		t.Fatalf("exit %d: %s", r.Code, r.Stderr)
	}
	var pools []map[string]string
	for _, d := range parseEnv(t, r).Decisions {
		if d.Name == "pool" {
			pools = append(pools, map[string]string{"value": d.Value, "source": d.Source})
		}
	}
	b, err := json.Marshal(pools)
	if err != nil {
		t.Fatal(err)
	}
	f.Golden(t, "run-pool-only-dry-run", string(b))
	r = f.Run(args...)
	for _, want := range []string{"pick: only ivan (caps enforced) for every key of this run", "from --pool-only", "ivan 5h cap 50%", "ivan week cap 60%", "from --pool-only-week", "pick now: ivan (only), from the cache (20s old)"} {
		if !strings.Contains(r.Stdout, want) {
			t.Errorf("missing %q:\n%s", want, r.Stdout)
		}
	}
	r = f.Run("resume", "--login", "auto", "--pool-only", "ivan", "--dry-run", "--last")
	if strings.Contains(r.Stderr, "unknown flag") {
		t.Errorf("resume does not take --pool-only: %s", r.Stderr)
	}
}

// TestPoolOnlyWhoamiAndLiveShow: a pinned run shows "only: NAME (caps
// enforced)" in whoami and live show; "in use" reads "none (…)" while
// the member is over its cap; live use sets and clears the pin.
func TestPoolOnlyWhoamiAndLiveShow(t *testing.T) {
	f := pickFixture(t)
	const id = "20261118-180000-only"
	dir := writeRun(t, f, id, startAgent(t, id), `{"run_id":"`+id+`","agent":"claude","start_login":"auto","in_use":"ivan","helper":"agx credential","pool_only":"ivan"}`)
	f.Env["AGX_RUN_ID"], f.Env["AGX_RUN_AGENT"], f.Env["AGX_RUN_PROFILE"], f.Env["AGX_RUN_LOGIN"], f.Env["AGX_RUN_HOME"] = id, "claude", "personal", "auto", f.Home+"/.claude"
	r := f.Run("whoami", "--color", "never")
	if r.Code != 0 {
		t.Fatalf("%d %s", r.Code, r.Stderr)
	}
	testkit.GoldenText(t, "whoami-pool-only", f.Normalize(r.Stdout))
	for _, want := range []string{"only:     ivan (caps enforced)", "in use:   ivan"} {
		if !strings.Contains(r.Stdout, want) {
			t.Errorf("missing %q:\n%s", want, r.Stdout)
		}
	}
	if strings.Contains(r.Stdout, "next:") {
		t.Errorf("next while the pin is in use:\n%s", r.Stdout)
	}
	if r := f.Run("whoami", "--json", "--field", "data.only"); strings.TrimSpace(r.Stdout) != "ivan" {
		t.Errorf("--field data.only %q", r.Stdout)
	}

	f.WriteFile(filepath.Join(dir, "live.jsonc"), `{"run_id":"`+id+`","agent":"claude","start_login":"auto","helper":"agx credential","pool_only":"ivan","pool_only_week":40,"no_key":"ivan over cap: week is 43% (cap 40%)"}`, 0o600)
	r = f.Run("whoami", "--color", "never")
	testkit.GoldenText(t, "whoami-pool-only-blocked", f.Normalize(r.Stdout))
	if !strings.Contains(r.Stdout, "in use:   none (ivan over cap: week is 43% (cap 40%))") || strings.Contains(r.Stdout, "next:") {
		t.Errorf("blocked:\n%s", r.Stdout)
	}
	delete(f.Env, "AGX_RUN_ID")
	r = f.Run("live", "show", "--id", id, "--color", "never")
	if r.Code != 0 {
		t.Fatalf("live show %d %s", r.Code, r.Stderr)
	}
	testkit.GoldenText(t, "live-show-pool-only", pinRunFacts(f.Normalize(r.Stdout)))
	for _, want := range []string{"only        ivan (caps enforced)", "in use      none (ivan over cap: week is 43% (cap 40%))"} {
		if !strings.Contains(r.Stdout, want) {
			t.Errorf("missing %q:\n%s", want, r.Stdout)
		}
	}
	if r := f.Run("live", "show", "--id", id, "--json", "--field", "data.no_key"); strings.TrimSpace(r.Stdout) != "ivan over cap: week is 43% (cap 40%)" {
		t.Errorf("--field data.no_key %q", r.Stdout)
	}

	r = f.Run("live", "use", "--id", id, "--login", "auto")
	if r.Code != 0 || strings.Contains(r.Stdout, "caps enforced") {
		t.Fatalf("clear: %d %q %q", r.Code, r.Stdout, r.Stderr)
	}
	if st := f.ReadFile(filepath.Join(dir, "live.jsonc")); strings.Contains(st, "pool_only") || strings.Contains(st, "no_key") {
		t.Errorf("not cleared: %s", st)
	}
	r = f.Run("live", "use", "--id", id, "--pool-only", "grace", "--pool-only-short", "10")
	if r.Code != 0 || !strings.Contains(r.Stdout, "only        grace (caps enforced)") {
		t.Fatalf("set: %d %q %q", r.Code, r.Stdout, r.Stderr)
	}
	if st := f.ReadFile(filepath.Join(dir, "live.jsonc")); !strings.Contains(st, `"pool_only": "grace"`) || !strings.Contains(st, `"pool_only_short": 10`) {
		t.Errorf("live.jsonc %s", st)
	}
	if r := f.Run("live", "use", "--id", id, "--pool-only", "grace", "--pool-only-week", "90"); r.Code != 2 || !strings.Contains(r.Stderr, "may only lower it") {
		t.Errorf("higher cap on live use: %d %q", r.Code, r.Stderr)
	}
}

// TestPoolOnlyClearedByEveryChoice: a pin set with agx live use
// --pool-only goes with --login POOL, --start-login and an empty
// --pool-only (which keeps the run's login), each removing its tighter caps and the
// last refusal too; a --pool-force set at launch goes the same way. agx
// live list shows a pin and a force in its PIN column, so a pinned run
// is told apart without agx live show.
func TestPoolOnlyClearedByEveryChoice(t *testing.T) {
	f := pickFixture(t)
	const id = "20261118-180000-clr1"
	dir := writeRun(t, f, id, startAgent(t, id), `{"run_id":"`+id+`","agent":"claude","start_login":"auto","helper":"agx credential","pool_force":"bob"}`)
	stateFile := filepath.Join(dir, "live.jsonc")
	listPin := func() string {
		t.Helper()
		r := f.Run("live", "list", "--json", "--field", "data.0.pin")
		if r.Code != 0 {
			t.Fatalf("list: %d %s", r.Code, r.Stderr)
		}
		return strings.TrimSpace(r.Stdout)
	}
	if got := listPin(); got != "bob (forced)" {
		t.Errorf("forced run's pin %q", got)
	}
	if r := f.Run("live", "list", "--color", "never"); !strings.Contains(r.Stdout, "PIN") || !strings.Contains(r.Stdout, "bob (forced)") {
		t.Errorf("list table:\n%s", r.Stdout)
	}
	pin := func() {
		t.Helper()
		if r := f.Run("live", "use", "--id", id, "--pool-only", "ivan", "--pool-only-week", "60"); r.Code != 0 {
			t.Fatalf("pin: %d %s", r.Code, r.Stderr)
		}
		// A refusal of the pinned member, as agx credential records it.
		st := f.ReadFile(stateFile)
		st = strings.Replace(st, `"pool_only": "ivan"`, `"pool_only": "ivan", "no_key": "ivan over cap: week is 61% (cap 60%)", "no_key_brief": "ivan over cap", "no_key_since": "2026-11-18T18:00:00Z", "when_none_usable": "stop"`, 1)
		f.WriteFile(stateFile, st, 0o600)
		if got := listPin(); got != "ivan (only)" {
			t.Errorf("pinned run's pin %q", got)
		}
	}
	cleared := func(how string, wantChosen string) {
		t.Helper()
		st := f.ReadFile(stateFile)
		for _, k := range []string{"pool_only", "pool_force", "no_key", "when_none_usable"} {
			if strings.Contains(st, `"`+k) {
				t.Errorf("%s left %s: %s", how, k, st)
			}
		}
		if !strings.Contains(st, wantChosen) {
			t.Errorf("%s: want %s in %s", how, wantChosen, st)
		}
		if r := f.Run("live", "show", "--id", id, "--color", "never"); strings.Contains(r.Stdout, "caps enforced") {
			t.Errorf("%s: live show still pinned:\n%s", how, r.Stdout)
		}
		if got := listPin(); got != "" {
			t.Errorf("%s: list pin %q", how, got)
		}
	}

	pin()
	if r := f.Run("live", "use", "--id", id, "--login", "auto"); r.Code != 0 {
		t.Fatalf("--login auto: %d %s", r.Code, r.Stderr)
	}
	cleared("--login auto", `"chosen_login": "auto"`)

	// The state the hand edit of 2026-12-03 had to undo: a pin with both
	// tighter caps, set at launch. --login auto removes every pool_only*
	// line.
	f.WriteFile(stateFile, `{"run_id":"`+id+`","agent":"claude","start_login":"auto","chosen_login":"auto","helper":"agx credential","pool_only":"ivan","pool_only_short":30,"pool_only_week":40}`, 0o600)
	if r := f.Run("live", "use", "--id", id, "--login", "auto"); r.Code != 0 {
		t.Fatalf("--login auto on a launch pin: %d %s", r.Code, r.Stderr)
	}
	if st := f.ReadFile(stateFile); strings.Contains(st, "pool_only") {
		t.Errorf("--login auto left a pool_only line: %s", st)
	}

	pin()
	if r := f.Run("live", "use", "--id", id, "--start-login"); r.Code != 0 {
		t.Fatalf("--start-login: %d %s", r.Code, r.Stderr)
	}
	cleared("--start-login", `"start_login": "auto"`)

	if r := f.Run("live", "use", "--id", id, "--login", "auto"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	pin()
	if r := f.Run("live", "use", "--id", id, "--pool-only", ""); r.Code != 0 {
		t.Fatalf("--pool-only '': %d %s", r.Code, r.Stderr)
	}
	cleared("--pool-only ''", `"chosen_login": "auto"`)

	for _, c := range []struct {
		args []string
		msg  string
	}{
		{[]string{"--pool-only", "", "--pool-only-week", "50"}, "--pool-only '' removes the pin; --pool-only-short and --pool-only-week need --pool-only NAME"},
		{[]string{"--login", "auto", "--allow-over-cap"}, "--allow-over-cap goes with --pool-only NAME"},
	} {
		if r := f.Run(append([]string{"live", "use", "--id", id}, c.args...)...); r.Code != 2 || !strings.Contains(r.Stderr, c.msg) {
			t.Errorf("%v: %d %q", c.args, r.Code, r.Stderr)
		}
	}
}

// TestPoolOnlyOverCapRefused: pinning a run to a member whose last
// reading is over a cap now is refused (the run would get no key and its
// agent's every request would fail), with the reading and the ways on;
// nothing is written. --allow-over-cap pins it with a warning. The same
// holds at launch.
func TestPoolOnlyOverCapRefused(t *testing.T) {
	f := pickFixture(t)
	const id = "20261118-180000-ovr1"
	dir := writeRun(t, f, id, startAgent(t, id), `{"run_id":"`+id+`","agent":"claude","start_login":"auto","helper":"agx credential"}`)
	before := f.ReadFile(filepath.Join(dir, "live.jsonc"))
	// ivan's week is 43% in the snapshot: a 40% cap for this run is over.
	r := f.Run("live", "use", "--id", id, "--pool-only", "ivan", "--pool-only-week", "40")
	if r.Code != 1 || !strings.Contains(r.Stderr, "ivan is over its cap now (week is 43% (cap 40%)") || !strings.Contains(r.Stderr, "--allow-over-cap") {
		t.Fatalf("over-cap pin: %d %q", r.Code, r.Stderr)
	}
	if after := f.ReadFile(filepath.Join(dir, "live.jsonc")); after != before {
		t.Errorf("refused pin written: %s", after)
	}
	r = f.Run("live", "use", "--id", id, "--pool-only", "ivan", "--pool-only-week", "40", "--allow-over-cap")
	if r.Code != 0 || !strings.Contains(r.Stderr, "pinned to ivan over its cap") || !strings.Contains(r.Stdout, "only        ivan (caps enforced)") {
		t.Fatalf("--allow-over-cap: %d %q %q", r.Code, r.Stdout, r.Stderr)
	}
	f.FakeAgent("claude")
	f.HomeDir(".claude")
	r = f.Run("run", "--login", "auto", "--pool-only", "ivan", "--pool-only-week", "40", "--dry-run")
	if r.Code == 0 || !strings.Contains(r.Stderr, "ivan is over its cap now") {
		t.Errorf("launch over cap: %d %q", r.Code, r.Stderr)
	}
	if r := f.Run("run", "--login", "auto", "--pool-only", "ivan", "--pool-only-week", "40", "--allow-over-cap", "--dry-run"); r.Code != 0 || !strings.Contains(r.Stderr+r.Stdout, "pinned to ivan over its cap") {
		t.Errorf("launch --allow-over-cap: %d %q %q", r.Code, r.Stdout, r.Stderr)
	}
}
