# Logins

Named logins: plan tokens, API keys, key helpers and login pools. [Logins](../logins.md) is the guide: the kinds, how each reaches the agent, and where a login can be set. No login command prints a token value, except [`agx login token`](#agx-login-token) when you ask for it. The examples below come from [`examples/acct-login-kinds`](../../examples/acct-login-kinds/README.md), [`examples/acct-login-manage`](../../examples/acct-login-manage/README.md), [`examples/acct-use-login`](../../examples/acct-use-login/README.md) [`examples/acct-login-token`](../../examples/acct-login-token/README.md) and [`examples/acct-login-pool`](../../examples/acct-login-pool/README.md), which run in the test suite. A login pool is made and changed here (`login add --kind pool`, `login edit --pool-…`); [Pools](pool.md) lists pools, shows their settings and the member each picks (`agx pool list`, `show`, `pick`).

## agx login list

Every login: kind, source (reference scheme, command, env variable, plain, stored, helper), detected kind, agents and account. Cost R; X with `--verify`.

DETECTED is the kind read from the token's public prefix, whatever the config says: `oauth-token` (a setup-token, billed to the plan), `api-key` (an API key, billed per use) or `unknown` (any other value). A detected kind that contradicts KIND reads `api-key (mismatch)`. It is filled when the token is cheap to read (a pasted token, a plain value, a `${VAR}` reference) or a pool probe recorded it, and is `—` otherwise; `--verify` resolves every token login, running its gopass or `$(…)` reference. Only the kind word is shown, never any part of the token. See [Is a login billed per use?](../logins.md#is-a-login-billed-per-use).

| Flag | Meaning |
|---|---|
| `--agent` | only logins that serve this agent |
| `--verify` | resolve every token login to detect its kind (runs command and plugin references, cost X) |

<!-- runnable -->
```sh
$ agx login list
NAME      AGENTS  KIND         SOURCE            DETECTED  ACCOUNT
carol     claude  oauth-token  reference gopass  —         —
gem-work  gemini  api-key      reference gopass  —         —
$ agx login list --agent claude --json --field data.*.name
["carol"]
```

## agx login show

One login: kind, source, account, provider, agents, and which profiles, defaults and bindings use it. Cost R.

| Flag | Meaning |
|---|---|
| `--id` | the login |
| `--agent` | show it as seen by this agent |

<!-- runnable -->
```sh
$ agx login use --id carol --profile work
profile work now uses login carol
$ agx login show --id carol
name     carol
agents   claude
kind     oauth-token
source   reference gopass
account  —
users    profile work
```

## agx login add

Add a login. Cost W (X with `--login-setup`). Guide: [Adding a login](../logins.md#adding-a-login).

The quickest way to add a token login is to give no value flag and paste the token at the hidden prompt agx then shows (`Paste the token for login alice (hidden): `); it is stored in `~/.agx/tokens.jsonc` (0600):

```sh
$ agx login add --name alice --agent claude --kind oauth-token
Paste the token for login alice (hidden):
added login alice (oauth-token, stored (tokens.jsonc))
```

| Flag | Meaning |
|---|---|
| `--name` | the login name |
| `--agent` | an agent it serves (repeat) |
| `--kind` | `oauth-token`, `api-key`, `api-key-helper` or `pool`; default the first agent's usual kind |
| `--account` | a display label, such as an email |
| `--provider` | the model provider, for agents with one key per provider (pi: `anthropic`, `openai`, …) |
| `--pool-own` | with `--kind pool`: a member login that is your own account, used up almost fully (repeat) |
| `--pool-shared` | with `--kind pool`: a member login that is a teammate's account, borrowed up to its caps (repeat) |
| `--pool-cap-short` | with `--kind pool`: a member's own 5-hour cap, `NAME=PERCENT` (0 to 100); `NAME=` removes it so the default applies (repeat) |
| `--pool-cap-week` | a member's own weekly cap, `NAME=PERCENT`; `NAME=` removes it (repeat) |
| `--pool-disable` | leave a member out of the pool (`enabled: false`; repeat) |
| `--pool-enable` | take a disabled member back (repeat) |
| `--pool-default-short` | the 5-hour cap of shared members without their own, in percent; empty removes it (default 50) |
| `--pool-default-week` | the weekly cap of shared members without their own; empty removes it (default 70) |
| `--pool-short-cutoff` | the 5-hour safety cutoff for every member, in percent; empty removes it (default 99) |
| `--pool-borrow-window` | a shared member goes first when its weekly reset is this close, a Go duration such as `48h` (`0s` never); empty removes it (default 48h) |
| `--pool-usage-max-age` | how old the usage cache may be before members are probed again, such as `60s`; empty removes it (default 60s) |
| `--pool-key-ttl` | how long Claude keeps a key before it asks again, at least `1s`; empty removes it (default 60s) |
| `--pool-picker` | a shell command that picks the member instead of the built-in rules; empty removes the picker |
| `--pool-order` | how the pool ranks its members: `urgency` (the most room to lose per hour first) or `deadline` (the soonest weekly reset first); empty: default `urgency` |
| `--pool-deadline-window` | under the urgency order, members whose weekly reset is this close (with at least `--pool-deadline-min-room` of room) go first, soonest reset first, like `24h`; `0s` never; empty: default `24h` |
| `--pool-deadline-min-room` | the least room, in percent up to the weekly cap reached at the reset, a member inside the deadline window needs to go first; empty: default 2 |
| `--pool-week-relax-window` | a member's weekly cap rises to its relax max over this long before its reset, like `24h`; `0s` never; empty: default `24h` |
| `--pool-max-sessions` | how many sessions one member takes before the next is used; `0` no limit; empty: default 4 |
| `--pool-sticky` | keep a session on its member while it is still in the pool, `true` or `false`; empty: default `true` |
| `--pool-sticky-leave-ratio` | a sticky session leaves its member when the member it would go to (the first that can take another session) is at least this many times as urgent; `0` never; empty: default 3 |
| `--pool-default-week-relax` | the weekly cap members reach at their reset, in percent; empty: default 95 |
| `--pool-cap-week-relax` | a member's own weekly cap at its reset, `NAME=PERCENT`; `NAME=` removes it (repeat) |
| `--pool-capacity` | a member's plan size relative to the others (only ratios matter: Pro 1, Max 5x 5, Max 20x 20), so its room counts for more work, `NAME=N`; `NAME=` removes it (repeat) |
| `--pool-group-cap-short` | the 5-hour cap of a group's members without their own, `own=PERCENT` or `shared=PERCENT`; `GROUP=` removes it (repeat) |
| `--pool-group-cap-week` | the weekly cap of a group's members without their own, `own=PERCENT` or `shared=PERCENT`; `GROUP=` removes it (repeat) |
| `--pool-group-cap-week-relax` | the weekly cap a group's members reach at their reset, `own=PERCENT` or `shared=PERCENT`; `GROUP=` removes it (repeat) |
| `--pool-probe-model` | a model to probe the members with when a session's own model is unknown, so its per-model weekly window applies, like `claude-fable-5-2` or `fable` (repeat; `''` removes `probe_models`) |
| `--until` | make this command's `--pool-cap-short`, `--pool-cap-week` and `--pool-cap-week-relax` an override that ends then (`accounts.NAME.override`): a duration (`6h`), a date and time (`2026-11-23T08:00`), `'DAY HH:MM'` (`'sun 23:59'`, the next such moment) or `HH:MM`, in the pool's timezone. An override that still applies keeps its other caps and takes the new end; `NAME=` drops that cap from it. See [schedules and overrides](../guides/pool-rules.md#schedules-and-overrides) |
| `--pool-clear-override` | end a member's override now (repeat) |
| `--pool-timezone` | the IANA time zone of the pool's schedules and `--until` times, like `Europe/Istanbul`; empty: this machine's local time |
| `--pool-schedule` | change the keys it gives of the schedule with that name and keep the rest, or create it: `'NAME [days=sat,sun] [hours=00:00-24:00] [members=shared] [timezone=ZONE] [short=N] [week=N] [week_relax_max=N] [week_before_reset=N] [release_before=5h]'` (days and members comma-separated; `week_before_reset` is the weekly cap of members whose weekly reset comes before the schedule ends). `key=` (empty) removes that key: `'weekend timezone='`, `'weekend week='`. A new schedule needs `days`, `members` and a cap; a change that leaves a schedule without one is refused. `'weekend week_before_reset=90'` changes that cap alone. Each changed key prints its own before/after line (`pool.schedules.weekend.caps.week_before_reset 95 -> 90`). A schedule may be named once per command across `--pool-schedule`, `--pool-schedule-replace` and `--pool-schedule-remove` (exit 2 otherwise) (repeat) |
| `--pool-schedule-replace` | write the whole schedule with that name, dropping every key it does not give, or create it: `'NAME days=sat,sun members=shared short=95 …'` (same keys and checks as `--pool-schedule`) (repeat) |
| `--pool-schedule-remove` | remove a schedule by name (repeat) |
| `--dry-run` | with `--kind pool`: show the keys it would write; write nothing |
| `--token-ref` | the token as a reference (`${gopass:…}`, `$(…)`, `${VAR}`) or a plain value, kept in config |
| `--stdin` | read the token from stdin into `tokens.jsonc` (0600) |
| `--prompt-token` | paste the token at a hidden prompt into `tokens.jsonc` (0600); the same as giving no source, said explicitly (needs a terminal) |
| `--login-setup` | run the agent's own token setup (`claude setup-token`), then store the pasted result (needs a terminal) |
| `--helper-command` | for `api-key-helper`: the command the agent runs |

Give one source. With none at a terminal, agx asks with a hidden prompt; without a terminal it exits 2 and names `--stdin`, `--token-ref` and `--helper-command`. A word typed after a flag that takes no value (`--prompt-token VALUE`) is refused without being repeated, since it may be a token. A `pool` login takes no source: it names member logins with `--pool-own` and `--pool-shared` and serves exactly one agent (Claude Code). Its caps, windows and timings take the `--pool-*` flags above (a member flag must name a member of the pool), and `--dry-run` shows every key it would write. See [Share a pool of Claude accounts](../guides/login-pool.md):

<!-- snippet: examples/acct-login-pool/session.txt#add -->
```sh
$ agx login add --name team --agent claude --kind pool --pool-own alice --pool-shared derek --pool-shared erin
added login team (pool, pool 1 own, 2 shared)
  pool.own     —  ->  alice
  pool.shared  —  ->  derek erin

$ agx login show --id team
name     team
agents   claude
kind     pool
source   pool 1 own, 2 shared
account  —
users    —

$ agx pool pick --id team
Pool: team (claude, order urgency)
Use: alice (own)
most room to lose: 69% left under its weekly cap with 144h to the reset (0.48%/h to use it all)
Source: cache (20s old)
Probe model: the agent's default (all-models windows only)
Rules: order urgency (default), deadline_window 24h (default), deadline_min_room 2 (default), week_relax_window 24h (default), defaults.week_relax_max 95 (default), max_sessions 4 (default), sticky true (default), sticky_leave_ratio 3 (default), shared_borrow_window 48h (default), short_unavailable_at_percent 99 (default), own_caps.short 95 (default), own_caps.week 98 (default), defaults.short 50 (default), defaults.week 70 (default)

Candidates (ready accounts in pick order):
- alice [own] #1 READY (5h 3%, week 29%, resets in 6 d 0 hr, room 69%, caps 95/98 (default), needs 0.48%/h)
- derek [shared] WAIT (5h 0%, week 15%, resets in 4 d 0 hr, room 55%, caps 50/70 (default), needs 0.57%/h) (shared reset not within 48h while an own account is usable)
- erin [shared] skip: 5h is 55% (cap 50%) (5h 55%, week 43%, resets in 3 hr 0 min, room 48.9% (52% by the reset), caps 50/91.9 (default)) (weekly cap 70% rises to 95% over the last 24h before the reset: 91.9% now)
```

Try it:

<!-- snippet: examples/acct-login-kinds/session.txt#add -->
```sh
$ agx login add --name carol --agent claude --kind oauth-token --token-ref '${gopass:personal/claude/carol}'
added login carol (oauth-token, reference gopass)

$ agx login add --name derek --agent claude --kind oauth-token --token-ref '$(gopass show -o personal/claude/derek)' --account e@example.com
added login derek (oauth-token, command gopass)

$ agx login add --name pasted --agent claude --kind oauth-token --stdin < ~/token.txt
added login pasted (oauth-token, stored (tokens.jsonc))

$ agx login add --name console --agent claude --kind api-key-helper --helper-command 'gopass show -o work/anthropic-api-key'
added login console (api-key-helper, helper gopass)

$ agx login add --name anthropic-key --agent claude --agent pi --kind api-key --provider anthropic --token-ref '${gopass:work/anthropic-api-key}'
added login anthropic-key (api-key, reference gopass)

$ agx login add --name gem-work --agent gemini --token-ref '${GEMINI_KEY_WORK}'
added login gem-work (api-key, env GEMINI_KEY_WORK)
```

Pitfalls:

- Codex has no token login (exit 4). `--login-setup` without a terminal exits 2:

<!-- snippet: examples/acct-login-kinds/session.txt#codex -->
```sh
$ agx login add --name codex-team --agent codex --token-ref '${gopass:work/codex}'
agx: Codex has no token login: it logs in with `codex login` (ChatGPT, API key or access token on stdin)
[exit 4]
```

<!-- snippet: examples/acct-login-kinds/session.txt#setup -->
```sh
$ agx login add --name newco --agent claude --kind oauth-token --login-setup
agx: no terminal: --login-setup runs the setup command, then asks you to paste the token it prints; pipe the token with --stdin
[exit 2]
```

- A name that exists is refused; change it with `agx login edit`.
- A pi `api-key` needs `--provider`: pi reads a different variable per provider. Without it: `pi reads a different variable per provider; pass --provider: one of …`; with a name pi does not know: `--provider "nope": pi has no api-key provider by that name; use one of …` (exit 2). See [`examples/acct-login-kinds`](../../examples/acct-login-kinds/README.md) region `provider`.

## agx login edit

Rotate or change a login. Every profile, default and binding that uses it keeps using it. Cost W (X with `--login-setup`; with `--prompt-token`, X for a gopass entry and Q for the check's probe). Guide: [Rotating and removing](../logins.md#rotating-and-removing).

| Flag | Meaning |
|---|---|
| `--id` | the login |
| `--agent` | replace the agents it serves (repeat) |
| `--kind` | a new kind |
| `--account` | a new display label; empty clears it |
| `--provider` | a new model provider; empty clears it |
| `--token-ref` | a new reference or plain value |
| `--stdin` | a new stored value from stdin |
| `--prompt-token` | paste a new token at a hidden prompt; it is written where the login keeps it, then checked (see below) |
| `--no-probe` | with `--prompt-token`: check the new token by resolving it only, never spending quota |
| `--login-setup` | run the agent's token setup again |
| `--helper-command` | a new helper command |
| `--pool-own` | a pool's own members, replacing the list (repeat) |
| `--pool-shared` | a pool's shared members, replacing the list (repeat) |
| `--pool-force` | make a pool always pick this member, over every rule; empty clears it |
| `--pool-cap-short` | a member's own 5-hour cap, `NAME=PERCENT` (0 to 100); `NAME=` removes it so the default applies (repeat) |
| `--pool-cap-week` | a member's own weekly cap, `NAME=PERCENT`; `NAME=` removes it (repeat) |
| `--pool-disable` | leave a member out of the pool (`enabled: false`; repeat) |
| `--pool-enable` | take a disabled member back (repeat) |
| `--pool-default-short` | the 5-hour cap of shared members without their own, in percent; empty removes it (default 50) |
| `--pool-default-week` | the weekly cap of shared members without their own; empty removes it (default 70) |
| `--pool-short-cutoff` | the 5-hour safety cutoff for every member, in percent; empty removes it (default 99) |
| `--pool-borrow-window` | a shared member goes first when its weekly reset is this close, a Go duration such as `48h` (`0s` never); empty removes it (default 48h) |
| `--pool-usage-max-age` | how old the usage cache may be before members are probed again, such as `60s`; empty removes it (default 60s) |
| `--pool-key-ttl` | how long Claude keeps a key before it asks again, at least `1s`; empty removes it (default 60s) |
| `--pool-picker` | a shell command that picks the member instead of the built-in rules; empty removes the picker |
| `--pool-order` | how the pool ranks its members: `urgency` (the most room to lose per hour first) or `deadline` (the soonest weekly reset first); empty: default `urgency` |
| `--pool-deadline-window` | under the urgency order, members whose weekly reset is this close (with at least `--pool-deadline-min-room` of room) go first, soonest reset first, like `24h`; `0s` never; empty: default `24h` |
| `--pool-deadline-min-room` | the least room, in percent up to the weekly cap reached at the reset, a member inside the deadline window needs to go first; empty: default 2 |
| `--pool-week-relax-window` | a member's weekly cap rises to its relax max over this long before its reset, like `24h`; `0s` never; empty: default `24h` |
| `--pool-max-sessions` | how many sessions one member takes before the next is used; `0` no limit; empty: default 4 |
| `--pool-sticky` | keep a session on its member while it is still in the pool, `true` or `false`; empty: default `true` |
| `--pool-sticky-leave-ratio` | a sticky session leaves its member when the member it would go to (the first that can take another session) is at least this many times as urgent; `0` never; empty: default 3 |
| `--pool-default-week-relax` | the weekly cap members reach at their reset, in percent; empty: default 95 |
| `--pool-cap-week-relax` | a member's own weekly cap at its reset, `NAME=PERCENT`; `NAME=` removes it (repeat) |
| `--pool-capacity` | a member's plan size relative to the others (only ratios matter: Pro 1, Max 5x 5, Max 20x 20), so its room counts for more work, `NAME=N`; `NAME=` removes it (repeat) |
| `--pool-group-cap-short` | the 5-hour cap of a group's members without their own, `own=PERCENT` or `shared=PERCENT`; `GROUP=` removes it (repeat) |
| `--pool-group-cap-week` | the weekly cap of a group's members without their own, `own=PERCENT` or `shared=PERCENT`; `GROUP=` removes it (repeat) |
| `--pool-group-cap-week-relax` | the weekly cap a group's members reach at their reset, `own=PERCENT` or `shared=PERCENT`; `GROUP=` removes it (repeat) |
| `--pool-probe-model` | a model to probe the members with when a session's own model is unknown, so its per-model weekly window applies, like `claude-fable-5-2` or `fable` (repeat; `''` removes `probe_models`) |
| `--until` | make this command's `--pool-cap-short`, `--pool-cap-week` and `--pool-cap-week-relax` an override that ends then (`accounts.NAME.override`): a duration (`6h`), a date and time (`2026-11-23T08:00`), `'DAY HH:MM'` (`'sun 23:59'`, the next such moment) or `HH:MM`, in the pool's timezone. An override that still applies keeps its other caps and takes the new end; `NAME=` drops that cap from it. See [schedules and overrides](../guides/pool-rules.md#schedules-and-overrides) |
| `--pool-clear-override` | end a member's override now (repeat) |
| `--pool-timezone` | the IANA time zone of the pool's schedules and `--until` times, like `Europe/Istanbul`; empty: this machine's local time |
| `--pool-schedule` | change the keys it gives of the schedule with that name and keep the rest, or create it: `'NAME [days=sat,sun] [hours=00:00-24:00] [members=shared] [timezone=ZONE] [short=N] [week=N] [week_relax_max=N] [week_before_reset=N] [release_before=5h]'` (days and members comma-separated; `week_before_reset` is the weekly cap of members whose weekly reset comes before the schedule ends). `key=` (empty) removes that key: `'weekend timezone='`, `'weekend week='`. A new schedule needs `days`, `members` and a cap; a change that leaves a schedule without one is refused. `'weekend week_before_reset=90'` changes that cap alone. Each changed key prints its own before/after line (`pool.schedules.weekend.caps.week_before_reset 95 -> 90`). A schedule may be named once per command across `--pool-schedule`, `--pool-schedule-replace` and `--pool-schedule-remove` (exit 2 otherwise) (repeat) |
| `--pool-schedule-replace` | write the whole schedule with that name, dropping every key it does not give, or create it: `'NAME days=sat,sun members=shared short=95 …'` (same keys and checks as `--pool-schedule`) (repeat) |
| `--pool-schedule-remove` | remove a schedule by name (repeat) |
| `--dry-run` | on a pool: show the changes; write nothing |

To change a token by hand, use `--prompt-token` and paste the new one (cost W, plus X to write a gopass entry, plus Q for the check's probe unless `--no-probe`). agx writes it where the login keeps it, so profiles and references stay as they are:

| The login's value | Where the new token goes |
|---|---|
| stored (`"stored": true`) | replaces the value in `tokens.jsonc`, as `--stdin` does |
| exactly one `${gopass:PATH}` reference | line 1 of that gopass entry; every line below it (notes such as `account:`) is kept byte for byte. agx reads the entry with `gopass show -n -f` and writes it back whole with `gopass insert -f PATH`, the content on stdin, never in argv. A missing entry is created holding just the token. `config.jsonc` is not touched |
| a plain value in config | moves to `tokens.jsonc` (`"stored": true`), as `--stdin` does |
| `$(command)`, `${VAR}`, another plugin's reference, or text mixed with a reference | refused (exit 4) before anything is asked: agx cannot write there. Change it where it lives, or replace the reference with a pasted token (`pbpaste \| agx login edit --id NAME --stdin`) |

Then agx resolves the login again and runs [`agx login check`](#agx-login-check) on it, one line under the summary:

```sh
$ agx login edit --id alice --prompt-token
Paste the new token for login alice (hidden):
changed login alice (oauth-token, reference gopass)
check  resolve ok, probe ok  5h 12%, 7d 40%
```

A check that fails (a mistyped or revoked token: `token rejected by the server`) exits 1 and says the new token is saved; paste again with `--prompt-token`. The pasted text is trimmed; an empty paste writes nothing and a multi-line one is refused (exit 1 for both). Without a terminal it exits 2 and names `--stdin`. The token is printed nowhere, `--json` included (`data.check` holds the check row).

On a pool, every key changes here: the members, the force, each member's caps and `enabled`, the defaults, the windows, the picker and the account label. Each changed key prints a line with its value before and after (`—` for a key that is not set); `--dry-run` prints the same lines and writes nothing, and flags that match the file print `no change` and write nothing. An empty value removes a key, so its documented default applies again. `--dry-run` is for pools only: a token login's value is read once (stdin, a setup command) and written as given. A login never becomes a pool in place, or the reverse: add a new one.

<!-- snippet: examples/acct-login-pool/session.txt#caps -->
```sh
$ agx login edit --id team --pool-cap-short alice=95 --pool-cap-week alice=98 --pool-cap-short erin=60 --pool-disable derek --dry-run
would change login team (--dry-run)
  pool.accounts.alice.short    —     ->  95
  pool.accounts.alice.week     —     ->  98
  pool.accounts.erin.short     —     ->  60
  pool.accounts.derek.enabled  true  ->  false

$ agx login edit --id team --pool-cap-short alice=95 --pool-cap-week alice=98 --pool-cap-short erin=60 --pool-disable derek
changed login team (pool, pool 1 own, 2 shared)
  pool.accounts.alice.short    —     ->  95
  pool.accounts.alice.week     —     ->  98
  pool.accounts.erin.short     —     ->  60
  pool.accounts.derek.enabled  true  ->  false

$ agx login edit --id team --pool-cap-short alice=95 --pool-cap-week alice=98
login team: no change (every value given is already set)

$ agx config set --key logins.team.pool.defaults.week --value 80
logins.team.pool.defaults.week = 80

$ agx pool pick --id team
Pool: team (claude, order urgency)
Use: erin (shared)
resets soonest: 52% left before its weekly cap reaches 95% at the reset in 3h (17.33%/h to use it all); its reset is within 24h (deadline_window), so using it first loses nothing
Source: cache (20s old)
Probe model: the agent's default (all-models windows only)
Rules: order urgency (default), deadline_window 24h (default), deadline_min_room 2 (default), week_relax_window 24h (default), defaults.week_relax_max 95 (default), max_sessions 4 (default), sticky true (default), sticky_leave_ratio 3 (default), shared_borrow_window 48h (default), short_unavailable_at_percent 99 (default), own_caps.short 95 (default), own_caps.week 98 (default), defaults.short 50 (default), defaults.week 80 (pool)

Candidates (ready accounts in pick order):
- erin [shared] #1 READY (5h 55%, week 43%, resets in 3 hr 0 min, room 50.1% (52% by the reset), caps 60 (member)/93.1 (pool), needs 17.33%/h, resets within deadline_window) (weekly cap 80% rises to 95% over the last 24h before the reset: 93.1% now)
- alice [own] #2 READY (5h 3%, week 29%, resets in 6 d 0 hr, room 69%, caps 95/98 (member), needs 0.48%/h)
- derek [shared] skip: disabled in config; no usage reading (no windows, reset unknown, caps 50 (default)/80 (pool))

$ agx login edit --id team --pool-enable derek --pool-cap-short erin= --pool-key-ttl 30s
changed login team (pool, pool 1 own, 2 shared)
  pool.accounts.erin.short     60     ->  —
  pool.accounts.derek.enabled  false  ->  true
  pool.key_ttl                 —      ->  30s
```

Refused, each exit 2 with nothing written: a cap outside 0 to 100 (`NaN` included), a value that is not `NAME=N`, a member the pool does not list, `--pool-disable` and `--pool-enable` for the same member, a duration that is not a Go duration or is negative, a `--pool-key-ttl` under `1s`, and a blank `--pool-picker`:

<!-- snippet: examples/acct-login-pool/session.txt#cap-refusals -->
```sh
$ agx login edit --id team --pool-cap-week erin=101
agx: --pool-cap-week erin=101: 101 is not a number from 0 to 100
[exit 2]

$ agx login edit --id team --pool-disable carol
agx: --pool-disable carol: carol is not a member of pool team (members: alice, derek, erin)
[exit 2]

$ agx config set --key logins.team.pool.accounts.erin.week --value 101
agx: --key logins.team.pool.accounts.erin.week takes a number from 0 to 100, not "101"
[exit 2]

$ agx config set --key logins.team.pool.accounts.erin.week --value high
agx: --key logins.team.pool.accounts.erin.week takes a number from 0 to 100, not "high"
[exit 2]
```

The rule and timed-cap flags are refused the same way: an unknown `--pool-order`, a `--pool-sticky` that is not `true` or `false`, a `--pool-capacity` of 0 or less, an unknown group in `--pool-group-cap-*` ([acct-pool-rules](../../examples/acct-pool-rules/README.md)); `--until` without a cap flag, in the past or unreadable, a `--pool-schedule` with an unknown day, bad hours, an unknown member, a cap over 100, a `key=` that leaves a schedule without its days, members or every cap, a schedule named twice in one command, and an unknown `--pool-timezone`:

<!-- snippet: examples/acct-pool-schedules/session.txt#refusals -->
```sh
$ agx login edit --id auto --until 6h
agx: --until ends the caps of this command's --pool-cap-short, --pool-cap-week or --pool-cap-week-relax NAME=N; give one
[exit 2]

$ agx login edit --id auto --pool-cap-short carol=95 --until 'someday 10:00'
agx: --until "someday 10:00": "someday" is not a day (mon, tue, wed, thu, fri, sat, sun); use a duration ("6h"), a date and time ("2026-11-23T08:00"), "DAY HH:MM" ("sun 23:59") or "HH:MM"
[exit 2]

$ agx login edit --id auto --pool-cap-short carol=95 --until 2026-11-01T08:00
agx: --until "2026-11-01T08:00" is not in the future
[exit 2]

$ agx login edit --id auto --pool-schedule 'late days=fri,sat2 members=shared short=90'
agx: --pool-schedule late: day "sat2" is not one of mon, tue, wed, thu, fri, sat, sun
[exit 2]

$ agx login edit --id auto --pool-schedule 'late days=fri hours=25:00-02:00 members=shared short=90'
agx: --pool-schedule late: hours "25:00-02:00": "25:00" is past 23:59 (24:00 only ends a window)
[exit 2]

$ agx login edit --id auto --pool-schedule 'late days=fri members=frank short=90'
agx: --pool-schedule late: frank is neither a member of the pool (alice, carol, derek, erin, fiona) nor a group (own, shared)
[exit 2]

$ agx login edit --id auto --pool-schedule 'late days=fri members=shared short=190'
agx: --pool-schedule late short: 190 is not a number from 0 to 100
[exit 2]

$ agx login edit --id auto --pool-schedule 'late days=fri members=shared week_before_reset=101'
agx: --pool-schedule late week_before_reset: 101 is not a number from 0 to 100
[exit 2]

$ agx login edit --id auto --pool-schedule 'weekend days='
agx: --pool-schedule weekend: days= removes the schedule's days, but a schedule needs them: give days=… instead, or remove the schedule with --pool-schedule-remove weekend
[exit 2]

$ agx login edit --id auto --pool-schedule 'weekend short= week_before_reset='
agx: --pool-schedule weekend: short= week_before_reset= leaves the schedule no cap, but a schedule needs one: give a cap a number instead, or remove the schedule with --pool-schedule-remove weekend
[exit 2]

$ agx login edit --id auto --pool-schedule 'holiday days=fri members=shared'
agx: --pool-schedule holiday: give at least one cap: short=, week=, week_relax_max= or week_before_reset=
[exit 2]

$ agx login edit --id auto --pool-schedule 'weekend short=90' --pool-schedule-remove weekend
agx: --pool-schedule-remove weekend and --pool-schedule weekend both change schedule weekend; give each schedule once (every key in one value)
[exit 2]

$ agx login edit --id auto --pool-timezone Mars/Olympus
agx: --pool-timezone: timezone "Mars/Olympus" is not an IANA time zone (like "Europe/Istanbul", "America/New_York", "UTC")
[exit 2]
```

Change one key of a schedule and keep the rest, remove one with `key=`, or replace the whole schedule ([change one value of a schedule](../guides/pool-rules.md#change-one-value-of-a-schedule)):

<!-- snippet: examples/acct-pool-schedules/session.txt#schedule-flags -->
```sh
$ agx login edit --id auto --pool-schedule 'weekend week_before_reset=90' --dry-run
would change login auto (--dry-run)
  pool.schedules.weekend.caps.week_before_reset  95  ->  90

$ agx login edit --id auto --pool-schedule 'weekend hours=06:00-24:00 release_before=' --dry-run
would change login auto (--dry-run)
  pool.schedules.weekend.hours           —   ->  06:00-24:00
  pool.schedules.weekend.release_before  5h  ->  —

$ agx login edit --id auto --pool-schedule-replace 'weekend days=sat,sun members=shared short=95' --dry-run
would change login auto (--dry-run)
  pool.schedules.weekend.caps.week_before_reset  95  ->  —
  pool.schedules.weekend.release_before          5h  ->  —

$ agx login edit --id auto --pool-schedule 'nights days=mon,tue,wed,thu,fri hours=22:00-07:00 members=erin short=80' --dry-run
would change login auto (--dry-run)
  pool.schedules.nights.days        —  ->  mon,tue,wed,thu,fri
  pool.schedules.nights.hours       —  ->  22:00-07:00
  pool.schedules.nights.members     —  ->  erin
  pool.schedules.nights.caps.short  —  ->  80

$ agx login edit --id auto --pool-schedule 'holiday days=thu,fri members=shared short=95 week_before_reset=95' --dry-run
would change login auto (--dry-run)
  pool.schedules.holiday.days                    —  ->  thu,fri
  pool.schedules.holiday.members                 —  ->  shared
  pool.schedules.holiday.caps.short              —  ->  95
  pool.schedules.holiday.caps.week_before_reset  —  ->  95

$ agx login edit --id auto --pool-schedule-remove weekend --dry-run
would change login auto (--dry-run)
  pool.schedules.weekend.days                    sat,sun  ->  —
  pool.schedules.weekend.members                 shared   ->  —
  pool.schedules.weekend.caps.short              95       ->  —
  pool.schedules.weekend.caps.week_before_reset  95       ->  —
  pool.schedules.weekend.release_before          5h       ->  —
```

Try it:

<!-- snippet: examples/acct-login-manage/session.txt#edit -->
```sh
$ agx login edit --id carol --token-ref '${gopass:personal/claude/carol-2}'
changed login carol (oauth-token, reference gopass)

$ agx login edit --id spare --stdin < ~/new-token.txt
changed login spare (oauth-token, stored (tokens.jsonc))

$ agx login edit --id derek --account derek@example.com
changed login derek (oauth-token, command gopass)

$ agx login edit --id console --kind api-key --token-ref '${gopass:work/anthropic-api-key}'
changed login console (api-key, reference gopass)

$ agx login edit --id anthropic-key --provider openai
changed login anthropic-key (api-key, reference gopass)

$ agx login edit --id anthropic-key --agent pi
changed login anthropic-key (api-key, reference gopass)

$ agx login edit --id console --kind api-key-helper --helper-command 'gopass show -o work/anthropic-helper'
changed login console (api-key-helper, helper gopass)

$ agx login edit --id spare --login-setup
agx: no terminal: --login-setup runs the setup command, then asks you to paste the token it prints; pipe the token with --stdin
[exit 2]

$ agx login edit --id carol --prompt-token
agx: no terminal: --prompt-token asks for the token at a hidden prompt; pipe it with --stdin (pbpaste | agx login edit --id carol --stdin)
[exit 2]

$ agx login edit --id derek --prompt-token
agx: login derek reads its token from a $(...) command (gopass); agx cannot write there
  change the token where it lives, or replace the reference with a pasted token: pbpaste | agx login edit --id derek --stdin
[exit 4]

$ agx login list
NAME           AGENTS  KIND            SOURCE                 DETECTED  ACCOUNT
carol          claude  oauth-token     reference gopass       —         —
derek          claude  oauth-token     command gopass         —         derek@example.com
console        claude  api-key-helper  helper gopass          —         —
anthropic-key  pi      api-key         reference gopass       —         —
spare          claude  oauth-token     stored (tokens.jsonc)  unknown   —
```

## agx login remove

Remove a login from config and `tokens.jsonc`. Refused while a profile, agent default or binding uses it, unless `--cascade`. Cost W.

| Flag | Meaning |
|---|---|
| `--id` | the login |
| `--cascade` | also clear it from the profiles, defaults, bindings and pools that use it |

Try it:

<!-- snippet: examples/acct-login-manage/session.txt#remove -->
```sh
$ agx login remove --id carol
agx: login carol is used by profile work
  agx login remove --id carol --cascade   (also clears it there)
[exit 2]

$ agx login remove --id carol --cascade
removed login carol
  cleared from profile work

$ agx profile list --agent claude
PROFILE    PROVIDER  HOME            ACCOUNT  STATE  LOGIN       BILLING
*personal  claude    ~/.claude                none   home login  plan
work       claude    ~/.claude-work           none   derek       plan
```

## agx login use

Set a default login for a profile, an agent, or this terminal. Cost W (`--terminal` only prints). Guide: [Using a login](../logins.md#using-a-login).

| Flag | Meaning |
|---|---|
| `--id` | the login |
| `--home-login` | the home's own login instead of a named one |
| `--profile` | make it this profile's default |
| `--agent` | make it this agent's default |
| `--terminal` | this terminal only: sets `AGX_LOGIN` through the [shell layer](../shell.md), or prints the `export` line |

Try it:

<!-- snippet: examples/acct-login-manage/session.txt#use -->
```sh
$ agx login use --id carol --profile work
profile work now uses login carol

$ agx login use --id derek --agent claude
agent claude now uses login derek

$ agx run --profile personal --dry-run --quiet --json --field data.decisions.3
{"name":"login","value":"derek (not resolved: --dry-run)","source":"agents.claude.defaults"}

$ agx login use --home-login --profile personal
profile personal now uses the home login

$ agx run --profile personal --dry-run --quiet --json --field data.decisions.3
{"name":"login","value":"home login","source":"profile personal"}

$ agx login show --id carol
name     carol
agents   claude
kind     oauth-token
source   reference gopass
account  —
users    profile work
```

Without the shell layer, `--terminal` prints the line to run:

<!-- runnable -->
```sh
$ agx login use --id carol --terminal
export AGX_LOGIN=carol
$ agx login use --home-login --terminal
unset AGX_LOGIN
```

Pitfalls: `--id` and `--home-login` are one choice; the login must serve the profile's or agent's agent.

## agx login check

Resolve logins and probe them with a minimal request. Cost X, and Q unless `--no-probe`. Exit 3 when some logins fail, 1 when all do. DETECTED is the kind read from each resolved token's prefix (as in `agx login list`); a login declared `oauth-token` whose token is an API key fails without a probe (`per-use-key`) unless its `allow_api_key` is set.

| Flag | Meaning |
|---|---|
| `--id` | the login (repeat); default every login |
| `--no-probe` | only resolve; spend nothing |

```sh
agx login check --id carol
```

Try it (`spare` reads `${SPARE_CLAUDE_TOKEN}`, which is not set; a key helper is run by the agent, never by agx):

<!-- snippet: examples/acct-login-manage/session.txt#check -->
```sh
$ agx login check --no-probe
agx: 1 of 5 logins failed: spare
NAME           KIND            SOURCE                  RESOLVE  DETECTED  PROBE    DETAIL
carol          oauth-token     reference gopass        ok       unknown   skipped  --no-probe
derek          oauth-token     command gopass          ok       unknown   skipped  --no-probe
console        api-key-helper  helper gopass           skipped  —         skipped  the agent runs the helper itself; agx never does
anthropic-key  api-key         reference gopass        ok       unknown   skipped  --no-probe
spare          oauth-token     env SPARE_CLAUDE_TOKEN  failed   —         skipped  login spare: SPARE_CLAUDE_TOKEN is not set
[exit 3]

$ agx login check --no-probe --id carol --id derek
NAME   KIND         SOURCE            RESOLVE  DETECTED  PROBE    DETAIL
carol  oauth-token  reference gopass  ok       unknown   skipped  --no-probe
derek  oauth-token  command gopass    ok       unknown   skipped  --no-probe
```

Pitfalls: a probe spends a few tokens of each plan; do not run it in a loop. An API key bills per token and has no plan windows to probe.

## agx login token

Print one login's token: the value and a newline on stdout, nothing else, for a pipe, a script or a Claude Code `apiKeyHelper`. It resolves the login's source (a stored value, `${gopass:…}`, `$(…)`, `${VAR}` or a plain value) and never refreshes a token. Cost X: a `$(…)` or gopass reference runs that local command; nothing goes over the network.

| Flag | Meaning |
|---|---|
| `--id` | the login |
| `--reveal` | print it even when stdout is a terminal |
| `--pool-force` | on a pool login: print this member's token, over the pool's rules (each rule it breaks is a `warning:` line on stderr) |
| `--pool-only` | on a pool login: print this member's token while the pool's rules allow it, else nothing (exit 1, `auto-pick`, one line naming why); not with `--pool-force` (exit 2) |
| `--pool-only-short` | with `--pool-only`: a lower 5-hour cap for that member, for this call only |
| `--pool-only-week` | with `--pool-only`: a lower weekly cap for that member, for this call only |

```sh
agx login token --id work-key | pbcopy
agx login add --name console --agent claude --kind api-key-helper --helper-command 'agx login token --id work-key'
```

On a `pool` login it picks a member by the pool's rules first (as [`agx pool pick`](pool.md#agx-pool-pick) does, probing members whose cached usage is old) and prints that member's token; a forced pick or a probe that fell back to the cache is a `warning:` line on stderr.

The second line makes any agx login, wherever its token lives, the `apiKeyHelper` of a Claude Code launch. The login may be a plan token (`oauth-token`) or an API key: Claude Code accepts either from a helper, which is how [live login](../guides/live-login.md) delivers plan tokens.

Check a token without showing it: `wc -c` prints its length plus one for the newline, and the first 12 hex digits of its SHA-256 are a fingerprint to compare with the one you expect (`printf '%s\n' "$EXPECTED" | shasum -a 256 | cut -c1-12`):

<!-- snippet: examples/acct-login-token/session.txt#check -->
```sh
$ agx login token --id ci | wc -c
14

$ agx login token --id ci | shasum -a 256 | cut -c1-12
2ca17f7da649
```

Refusals. Each is exactly this one line on stderr, without hint lines, and stdout stays empty:

| Case | Exit | stderr |
|---|---|---|
| stdout is a terminal, no `--reveal` | 2 | `agx: stdout is a terminal; pipe it (\| pbcopy) or add --reveal` |
| `--json` or `--field` | 2 | `agx: login token prints the bare value for scripts and apiKeyHelper; it takes no --json or --field` |
| no `--id` | 2 | `agx: --id is required: the login name (agx login list)` |
| unknown login | 1 | `agx: unknown login NAME` |
| `api-key-helper` login | 4 | `agx: login NAME is an api-key-helper: it has no token to print; the agent runs its helper command itself` |
| `pool` login, no member usable | 1 | `agx: pool NAME: no member is usable: …`, each member with its reasons |
| a reference that does not resolve | 1 | the reason, as `agx login check` gives it, such as `agx: login NAME: VAR is not set`; never a value |

The whole sequence, to try on your own machine with one of your logins in place of `work-key` and a Claude profile in place of `work`:

```sh
agx login token --id work-key                                # refused: stdout is a terminal
agx login token --id work-key --reveal                       # prints it on the terminal
agx login token --id work-key | wc -c                        # length + 1
agx login token --id work-key | shasum -a 256 | cut -c1-12   # fingerprint
agx login token --id work-key | pbcopy                       # to the clipboard (macOS)
agx login token --id work-key --json                         # refused: the output is the bare value
agx login token --id nosuch                                  # refused: unknown login
agx login add --name console --agent claude --kind api-key-helper --helper-command 'agx login token --id work-key'
agx run --profile work --login console --dry-run             # settings apiKeyHelper … from login console
agx login remove --id console
```

Try it (from [`examples/acct-login-token`](../../examples/acct-login-token/README.md); the test runner gives stdout a pipe):

<!-- snippet: examples/acct-login-token/session.txt#sources -->
```sh
$ agx login token --id ci
fake-ci-token

$ agx login token --id carol
fake-token-carol

$ agx login token --id derek
fake-token-derek

$ agx login token --id pasted
fake-pasted-token
```

<!-- snippet: examples/acct-login-token/session.txt#refusals -->
```sh
$ agx login token --id vault
agx: login vault is an api-key-helper: it has no token to print; the agent runs its helper command itself
[exit 4]

$ agx login token --id ci --json
agx: login token prints the bare value for scripts and apiKeyHelper; it takes no --json or --field
[exit 2]

$ agx login token --id spare
agx: login spare: SPARE_CLAUDE_TOKEN is not set
[exit 1]

$ agx login token
agx: --id is required: the login name (agx login list)
[exit 2]

$ agx login token --id nosuch
agx: unknown login nosuch
[exit 1]
```

Pitfalls: stdout on a terminal is refused (exit 2) unless you add `--reveal`, so a token does not land in scrollback by accident. `--json` and `--field` are refused (exit 2): the output is the bare value. An `api-key-helper` login has no token of its own and is refused (exit 4); agx does not run its command. An unknown login is `not-found` (exit 1), and a reference that does not resolve fails with the same message as `agx login check`, never a value. Every error is exactly one line on stderr, without hint lines, and stdout stays empty, so a script or an `apiKeyHelper` (Claude shows its stderr in `/status`) gets just the reason.
