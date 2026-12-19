# Changelog

All notable changes to agx are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and agx uses [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.4.28] - 2026-12-19

Use cases: (1) bob keeps a Codex home for side work and does not open Codex for a week. Its saved access token goes stale (agx never refreshes a vendor's login, by rule), so `agx usage --profile codex` said only `no row answered: codex (rejected)`, and `agx profile list` kept showing the plan named by the old token (Free) after bob had moved to Pro. Nothing said the login was stale or what to do; one Codex run fixed it. Now agx says the login is stale and names both fixes. (2) agx v0.4.27 recognised Claude's Extra usage window by its raw header name, because agentio returned it unlabelled and counted it like a plan limit; agentio now marks every window as a plan window or Extra usage, and agx takes that marking.

### Fixed

- A home whose saved login has expired, or whose token the vendor refuses, says so: the row's reason is `stale login: the saved access token expired at …` or `stale login: the server refused the saved access token`, followed by the fix (`run codex once to refresh it, or codex login`; a non-default home names its home variable, `CODEX_HOME=… codex login`). The command's error repeats it: `no row answered: codex (rejected: stale login; run codex once to refresh it, or codex login)`. The plan read from that login is shown `(stale)`. Works for every agent with a login command (Claude too); agx still never refreshes or prints a token.
- `agx profile list` marks an expired login's plan `(stale)` and prints the fix under the table (`codex: stale login; run codex once to refresh it, or codex login`). A token the vendor refuses before its expiry looks fine on disk; `agx usage` tells.

### Added

- `--json`: `fix` and `plan_stale` on a `agx usage` row and an `agx profile list` row; `kind` (`plan` or `extra`) on every usage window, so a script can leave Extra usage out the way agx does. Login-usage cache entries keep the window kind too (an older entry without it reads as a plan window).

### Changed

- agx takes Claude's Extra usage marking and label from agentio (`agentio` v0.1.3, `agentio/claude` v0.1.5: `Window.Kind` `WindowExtra`, label `Extra usage` from both the usage endpoint and the probe's `overage` headers); the stand-in that relabelled the probe's `overage` window is gone. Which windows block is unchanged: only plan windows (5-hour, daily, weekly, all models or one model), never Extra usage, and never a window kind agx does not know.

### Tests

- Hermetic, on a fake `CODEX_HOME` whose `auth.json` holds synthetic JWTs (made-up claims, plan `free`, fake signatures): an access token that expired two days ago is refused before any request; one the fake server answers 401 costs one request; both rows say `stale login` with the fix, mark the plan stale, and the error names the fix; `agx profile list` shows the expired one `expired` with the fix and no request. Neither `--json`, the text views nor the errors contain any token value (access, id or refresh token, or a signature). The same through the real binary for the expired case. Each test fails on v0.4.27.
- An Extra usage window with a plan-like length (a week) at 100% `rejected` leaves the row `ok`, `LEFT` and the auto-pick score on the plan windows, and a cache entry usable: proof that agx uses agentio's marking, not only the window length. The 59,049-combination window property test, the v0.4.27 regression tests and the old-cache test stay green.

## [0.4.27] - 2026-12-19

Use case: bob shares a login pool of Claude accounts with his team. alice's account has Extra usage (pay-as-you-go beyond the plan) turned on, and this month's Extra usage is spent: Claude's probe answers her 5-hour, weekly and Fable windows at 0% `allowed` and her overage window at 100% `rejected` until 1 Jan. agx read any all-models window at 100% as the account being full, so alice was `limit-reached`, `agx pool pick --id auto` skipped her, and the team's sessions piled onto the busier members and hit 429s, while a plain request on alice worked. Now only the windows that stop Claude answering (5-hour, weekly, per-model) can block a member; Extra usage is shown in `agx usage` as `Extra usage` and never blocks.

### Fixed

- A row is `limit-reached`, and a pool member is blocked, only by a plan window: an all-models 5-hour, daily or weekly window at 100% or `rejected` by the vendor, or for a session's model a per-model window at its cap or refused. Claude's Extra usage window (the probe's `overage` window, the usage endpoint's `extra_usage`) and any window kind agx does not know (no length, or a month) never block, never count in `LEFT` and are never a pool cap. Before, any all-models window at 100% made the account `limit-reached`, Extra usage included, and `LEFT` was 0%.
- Auto-pick (`--auto-profile`, `--auto-login`) scores and skips candidates by the same plan windows: Extra usage at 100% no longer skips a home or login as `rate-limited`, and no longer counts in its score.
- An all-models plan window the vendor answers `rejected` below 100% now makes the row `limit-reached` too: the vendor refuses requests on it.
- A login-usage cache entry an older agx wrote as `limit-reached` only because of its Extra usage window is judged again by its windows, so the pool takes the member at once instead of after `usage_max_age`.

### Changed

- The probe's `overage` window shows as `Extra usage` in `agx usage` and `agx login check`, the same label as the usage endpoint's.

### Tests

- Hermetic, on probe headers shaped like Claude's (per window `-utilization`, `-reset`, `-status`, plus the overall status, fallback, `overage-disabled-reason` and representative-claim): a property test over 59,049 combinations of the 5-hour, weekly, per-model, overage and two unknown windows, each empty, half or full and `allowed`, `allowed_warning` or `rejected`, checks that the row is `limit-reached` only by an all-models plan window, `LEFT` counts plan windows only, and the pool blocks the member only by a 5-hour, weekly or per-model window. The usage endpoint's `extra_usage` block never limits a row. The report as a regression test: every plan window 0% `allowed`, overage 100% `rejected` gives status `ok` and `pool pick` picks that member, live and from an old cache entry. The fake vendor now answers Extra usage and window statuses.
- A gated check (`AGX_E2E_CLAUDE=1`, never in the default gate) probes one real login and fails when its answer carries a window kind the fixtures do not cover: `AGX_E2E_CLAUDE=1 AGX_E2E_CLAUDE_LOGIN=NAME go test -count=1 -run TestClaudeProbeWindowKinds -v ./internal/e2e/`.

## [0.4.26] - 2026-12-15

Use case: alice keeps her Claude tokens in gopass, one entry per account with the token on line 1 and notes below it (`account: alice@example.com`, `weekly_reset: mon 09:00`, `minted_at: …`), and her agx logins point at them (`"token": "${gopass:personal/claude/alice-oauth-token}"`). When she mints a new token she wants to type or paste it once. Until now `agx login edit --id alice` with no flags said there was nothing to change, and changing the token meant a pipe recipe that read the entry, swapped the first line and wrote it back by hand, or `--stdin`, which moved the login off gopass into `tokens.jsonc`. Now `agx login edit --id alice --prompt-token` asks for the new token at a hidden prompt, writes it where the login keeps it, keeps every other line, and checks it.

### Added

- `agx login edit --id NAME --prompt-token`: paste a new token at a hidden prompt (`Paste the new token for login NAME (hidden): `). agx writes it where the login keeps it: line 1 of the gopass entry for a login that is exactly one `${gopass:PATH}` reference (every other line of the entry kept byte for byte; read with `gopass show -n -f`, written back whole with `gopass insert -f PATH`, the content on stdin and never in argv; a missing entry is created holding just the token; `config.jsonc` untouched), or `tokens.jsonc` for a stored login (a plain value in config moves there, as with `--stdin`). A `$(…)`, `${VAR}`, other-plugin or mixed reference is refused (exit 4) before anything is asked, naming `--stdin`. Without a terminal it exits 2 and names `--stdin`. The pasted text is trimmed; an empty or multi-line paste writes nothing.
- After a prompted token is written, agx resolves the login again and runs `agx login check` on it, shown as a `check` line (`data.check` in `--json`): one probe (cost Q), or resolve only with the new `--no-probe` on `agx login edit` (refused without `--prompt-token`). A failed check exits 1 and says the new token is saved.
- `--prompt-token` on `agx login add` too: the hidden prompt add already shows with no source, said explicitly. `agx login add --help` and the docs now say plainly that adding a login is `agx login add --name alice --agent claude --kind oauth-token` and a paste.
- The `login` package can write a token into a gopass entry (`login.GopassPath`, `login.GopassWriter.ReplaceFirstLine`, over an injected `login.ProgramRunner`); `internal/run.Capture` runs a program with stdin and captures its output, so `internal/app` still starts no process itself.

### Changed

- `agx login edit` with nothing to change names `--prompt-token` in its message.
- A stray word after a flag of `agx login add` or `agx login edit` (`--prompt-token VALUE`) is refused without being repeated (`unexpected argument (not shown: it may be a token)`): it may be a token, and a token never reaches output.

### Tests

- Hermetic, on a fake gopass script that keeps entries in a temp folder: a gopass-reference login keeps its note lines (also CRLF, no final newline, blank lines) and the token never reaches gopass's argv; a missing entry is created; a stored login is replaced and a plain value moves to `tokens.jsonc`; `$(…)`, `${VAR}`, mixed references and helper logins are refused before the prompt; no terminal is refused; dismissed, blank and multi-line pastes write nothing; the check probes once, `--no-probe` spends nothing, and a rejected token is saved and reported; gopass read and write failures name the login and path and never a value. The no-leak sweep covers `login edit --prompt-token` and a token typed after the flag on add and edit.

## [0.4.25] - 2026-12-03

Use case: you run many Claude sessions on one login pool and want to move them all onto one teammate's account for a while, keeping the caps you agreed with them, then hand them back. Pinning 18 sessions with `agx live use --pool-only alice` while alice was already over her 5-hour cap stopped every one of them: a pin never moves to another member, so each key request got no key and Claude failed every request. Getting the sessions back was not obvious either: `agx live list` did not show which runs were pinned, `--pool-only ''` was refused, and sessions moved to Claude Code's background mode (`claude attach`) read `ended`, so `agx live use` refused to switch them at all. Now a pin on a member over its cap is refused before anything changes, `agx live list` shows each run's pin, `--pool-only ''` removes one, and a session in background mode stays a live run that can be switched.

### Fixed

- A Claude session moved to Claude Code's background mode (`claude attach`) was reported `ended`: background mode ends the process agx started and hosts the conversation in a new process (`claude.exe --session-id …` under `--bg-pty-host`), which keeps asking `agx credential` for keys. agx then refused `agx live use` on it (`run RUN has ended`), left it out of `agx live list` and of a pool's session count (`max_sessions`), `agx doctor` listed it as ended, and `agx clean --yes` deleted its run folder, after which every key request of that session failed. agx now follows a live run whose recorded process ended to a later process of the same agent binary whose start environment carries the run's `AGX_RUN_ID`: the run is `alive` with the reason `running as pid 4242; the agent moved there from pid 4100`, and `agx live list` shows that pid and finds its conversation. One process-table read and one environment read for every such run; a shell or server left behind with the variable, or a process older than the run, is not followed; where environments cannot be read (Windows) nothing is followed.
- `agx live use` cleared a run's refusal message (`no_key`) on a new choice but kept `no_key_brief`, `no_key_since` and `when_none_usable`, so `--json` still described the old choice's refusal. All four go now.
- `docs/guides/run-folders.md` named the liveness of a running agent `running`; it is `alive` (`running` is its reason).

### Changed

- `agx live use --pool-only MEMBER` and a launch's `--pool-only MEMBER` (`agx run`, `new`, `resume`) check the member's usage first, from the login-usage cache (no probe, cost R). A member over one of its caps now (with the run's `--pool-only-short` / `--pool-only-week`) is refused with its reading and the ways on, and nothing is written: `agx: --pool-only alice: alice is over its cap now (5h is 54% (cap 50%); last reading 20s old), so the run would get no key and every request of its agent would fail`, hint: pin a member with room, raise the cap, or add `--allow-over-cap` (exit 1 from `live use`, 125 from a launch). A member with no reading, or blocked for another reason (status, `max_sessions`), is pinned with a warning; its first key request decides with a fresh reading.
- `agx live list` has a `PIN` column (also in `--wide`, and `pin` in `--json`): `alice (only)` for a `--pool-only` pin, `bob (forced)` for a run's `--pool-force`, `—` when the pool's rules pick. A pinned run used to look like any other there.

### Added

- `--allow-over-cap` on `agx live use`, `agx run`, `agx new` and `agx resume`, with `--pool-only`: pin the member even though it is over a cap now; agx warns and the session waits for a key until the member is under its caps.
- `agx live use --id RUN --pool-only ''` removes a run's pin (with its tighter caps and any `--pool-force`) and keeps the login it is on. `--login` and `--start-login` keep removing it, as before; the usage error without a choice now names `--pool-only ''`.
- Tests: the owner's sequence (pin, then `--login auto`), `--start-login` and `--pool-only ''` each clearing the pin, its caps, a launch-time `--pool-force` and the refusal fields; the `PIN` column; refusing an over-cap pin on `live use` and at launch, with nothing written, and `--allow-over-cap`; following a run to a moved process for `live list`, `live use` and `clean`, with a left-behind shell and an older process not followed and one environment read for every ended run.

## [0.4.24] - 2026-12-03

Use case: you are in a project folder and want to pick up one of its chats. You remember part of its id (from a run folder, a log or another terminal) or a word of its title, not its place in a list of fifty. agx v0.3 let you type to find it; since the rewrite the picker only took a row number. Now `agx resume` (with any login, `--login auto` too) opens a picker of this folder's chats where typing part of an id, title or folder filters the list, and Enter resumes the chat.

### Added

- The pickers search. With `fzf` on `PATH` every agx picker runs fzf, as agx v0.3 did: inline below the prompt, type to filter, Enter picks, Esc or Ctrl-C cancels with exit 1 (fzf reads Ctrl-C as a key, so it is a dismissal there, not the 130 of an interrupt); a checklist is `fzf --multi` (Tab marks, Ctrl-A marks all, Enter accepts). Without fzf the numbered list stays, and an answer that is not a row number filters it: every typed word must appear in the row, in any case; one match is the answer, several are shown again numbered afresh, none says `no row matches "…"`. A checklist never ticks a row from a search alone: you type the numbers or `all` after it. This covers `agx resume` and its `--picker folder`, the agent and shared-home profile questions, `agx config init`, `agx conversation move --picker` and `agx usage --login-picker`.
- A resume row shows only the first 8 characters of the id and cuts long titles and folders; the full id, and the whole title or folder when cut, are searched too (fzf shows them dimmed after the row), so a pasted id finds its chat.
- `AGX_PICKER=plain` forces the numbered list even when fzf is installed, for a terminal or tmux setup where fzf misbehaves, and for scripted tests.
- Tests: the numbered list's search (one match, several, none, hidden full id, an all-digit id that is not a row number, checklist search), the fzf path through a fake `fzf` script (rows and arguments, single and multi pick, Esc, no match, failures, Ctrl-C while it runs), the choice between the two, and resuming by typing part of a full id.

## [0.4.23] - 2026-11-26

### Fixed

- A pool's caps were not kept once every member was over them. When no member was usable, `agx credential` (the key helper Claude runs) exited 1, and Claude Code, tested with 2.1.330, answers a failing helper by printing `apiKeyHelper failed` and carrying on with the key it already holds: every request still succeeded. Sessions on such a pool kept a shared member running past 100% of its 5-hour window for more than an hour while agx refused every key request. The unit tests only checked agx's side (exit code and message); nothing ran the real Claude against a refusing helper. Now the helper hands Claude a placeholder instead (below): in the same test Claude made one more request on its old key, then got 401 on every request, spent nothing, and kept asking for a key (ten more times in two and a half minutes with 2.1.332, in the new end-to-end test).

### Changed

- When `agx credential` cannot hand out a key for its run (no pool member usable, a `--pool-only` member over its cap, a member or login whose token is a per-use API key, a login that does not resolve), it prints `agx-no-account-usable` on stdout instead of a key and exits 0, with the reason on stderr (`agx: warning: no key handed out: pool auto: no member is usable: …`). The word is fixed, public and not a token (no vendor prefix, never stored), so Claude's next request fails authentication instead of reusing the old key; Claude retries the request about ten times over four to five minutes (`401 invalid x-api-key · retrying in 3s · attempt 3/10`) and goes on by itself if a key becomes usable in that time; after the last try it stops the turn (`Invalid API key · Fix external API key`, `Once fixed, resend your message`), and `continue` goes on once an account is usable. Checked with Claude Code 2.1.332 in an interactive session: it went on by itself when the key came back after about a minute and a half, and stopped the turn after about four and a half minutes without one. Limits: one request after the refusal still uses the old key (Claude refreshes in the background), and usage readings can be up to `usage_max_age` (60s) old, so an account can go about a minute past its cap. A failure before the run is known (`AGX_RUN_ID` unset, no such run) still exits 1 or 2. `--json` adds `refused` and `refused_brief`.
- `agx live list` says which session each run is: its default columns are `RUN`, `LABEL`, `FOLDER` (`~`-shortened), `PID`, `IN USE`, `LAST KEY` and `LIVENESS`. `IN USE` reads `none (all over caps) since 10:52` while a run waits for a key, and `alice (no key since 10:52: …; the agent keeps its key)` under `keep`. `AGENT`, `PROFILE`, `STARTED ON` and `NEXT` moved to `--wide`.
- `agx whoami` shows the refusal as `in use:  none (all over caps) since 10:52` with the full reason under `no key:`, and the run's `label:`.
- A launch's dry run of a live or pool run adds `when no key is usable: stop (the agent waits for a usable key)` with its source, and `statusLine agx statusline (the account in use)` under `settings`.

### Added

- `when_none_usable`: `stop` (the default, above) or `keep` (the old behaviour: exit 1, the agent goes on with its old key, past the caps), as `logins.<pool>.pool.when_none_usable` for one pool and `live.when_none_usable` for every live run; the pool's wins. `agx pool show` lists it with its source (`pool`, `live`, `default`). Guide: [when no account is usable](docs/guides/pool-rules.md#when-no-account-is-usable).
- `live.jsonc` records what the key helper last did, as stable fields any tool may read: `in_use_since` (when the login in use last changed), `key_at` (when a real key was last handed out), and after a refusal `no_key` (one line), `no_key_brief` (a few words: `all over caps`, `no member usable`, `alice over cap`, `api key refused`, `key not resolved`), `no_key_since` (the first refusal of a streak) and `when_none_usable` (how it was answered). A key handed out again clears them.
- `agx whoami --json`: `in_use_text`, `in_use_since`, `key_at` and `label`.
- `agx statusline`: one line naming the account a live or pool session is on now (`pool auto: alice · 5h 40% · week 61%`, `pool auto: none (all over caps) since 10:52`, `login carol`), from `live.jsonc` and the login-usage cache only (cost R, no network); nothing outside a live session. A live run's launch writes it as Claude Code's `statusLine`, so every pool session shows its account as it switches, unless you set your own status line (in any of Claude's settings files for that home and folder, the profile's settings or `--setting`), which is kept; `live.status_line: false` turns it off.
- `--label TEXT` on `agx run`, `agx new` and `agx resume` (else `AGX_RUN_LABEL` at launch) names a run for people and tools; agx gives it no meaning and knows no launcher. It is kept in `run.jsonc` and shown by `agx live list`, `agx live show` and `agx whoami`; `AGX_RUN_LABEL` is removed from the agent's environment so an agx started inside the session does not take it.
- `run.jsonc` records the terminal (`tty`) and the name of the program that started agx (`parent`), and `live.record_env` (default empty) names environment variables whose values a run records at launch (`env`).
- `agx live list --wide` (adds `AGENT`, `PROFILE`, `TTY`, `PARENT`, `STARTED ON`, `NEXT`, `SINCE`, `CONVERSATION`, `TITLE`), and `--json` with every field: `folder_short`, `label`, `pid`, `tty`, `parent`, `env`, `conversation_id` and `conversation_title` (the conversation running in that process, when the agent lists its live sessions), `in_use_since`, `in_use_text`, `key_at`, `no_key_brief`, `no_key_since`, `when_none_usable`. `agx live show` adds the same as lines (`label`, `pid`, `tty`, `parent`, `env NAME`, `conversation`, `in use since`, `no key`, `last key`).
- A gated end-to-end test that runs the real `claude` through `agx run --live-login` with a helper that hands out a real key once and then refuses, and fails if Claude's requests do not stop: `AGX_E2E_CLAUDE=1 AGX_E2E_CLAUDE_LOGIN=NAME go test -count=1 -run TestClaudeStopsOnRefusal -v ./internal/e2e/` (`AGX_E2E_CLAUDE_KEEP=1` also runs the `keep` control, which must finish). It spends a few haiku requests; run it again after each Claude Code update.
- Tests: every refusal path of `agx credential` under `stop` and `keep` (stdout, exit code, the stderr line, `live.jsonc`), recovery once a member is usable again, the `in use` text, `agx live list`, `live show` and `whoami` output, and 26 new mutants in `task mutation` (the refusal answer and its record, the in-use text, the status line, the label and records): 260/260 caught.

## [0.4.22] - 2026-11-22

### Changed

- `agx login edit --pool-schedule 'NAME key=value …'` on a schedule that exists changes only the keys it gives and keeps every other key. It used to replace the whole schedule, so `--pool-schedule 'weekend days=sat,sun members=shared short=95 week_before_reset=95'` silently dropped the schedule's `timezone`, `hours`, `release_before` and other caps. `--pool-schedule 'weekend week_before_reset=90'` now changes that cap alone. A new name still creates a schedule, which needs `days`, `members` and a cap.
- The change lines of a schedule edit name each changed key (`pool.schedules.weekend.caps.week_before_reset  95  ->  90`, `pool.schedules.weekend.timezone  Asia/Tokyo  ->  —`), in the dry run too, instead of one line with the whole list before and after, so a removed value is visible.
- A schedule may be named once per command across `--pool-schedule`, `--pool-schedule-replace` and `--pool-schedule-remove` (exit 2), so the result never depends on the order of the flags.

### Added

- `key=` (empty) in a `--pool-schedule` value removes that key: `'weekend timezone='` (the pool's zone applies again), `'weekend week='`, `'weekend release_before='`. A change that leaves a schedule without its days, members or every cap is refused and names the key that removed it.
- `--pool-schedule-replace 'NAME …'` on `agx login add` and `agx login edit` writes the whole schedule and drops the keys it does not give (the old behaviour, now explicit).
- `agx pool show` lists `probe_models` with its source (`none (default)` when unset).
- Example `acct-pool-rules`: every rule flag as a dry run and one write, `agx pool show` with sources, the pick under `urgency` and `deadline`, and `agx pool pick --model fable` skipping a member whose Fable week is full. CLI tests for `agx pool pick --model`.
- Tests: the owner's case (an edit without `timezone` keeps it), `key=` removal, replace, create, checks after the merge, repeated flags and the dry run; 19 new mutants (schedule merge and replace, `--pool-schedule-remove`, `--pool-clear-override`, `agx pool prune`, the pool log's `usage=`/`models=`, `probe_models` in pool show).
- `task mutation` fails on a break that does not compile, since no test ran for it. Eleven breaks only "passed" that way; each now builds and is caught by the tests, and one (an empty `probe_models` name allowed) pointed at tests that never covered it. Its timeout is 90 minutes.

### Fixed

- Docs: the config reference lists the schedule and override flags, the usage history file and the cap order with overrides and schedules; `agx pool show` and `agx pool pick --json` field lists name `override`, `schedules`, `room_at_reset_percent`, `needs_percent_per_hour` and `deadline`; the guide's "every value" table names every flag (relax caps per group and member, `enabled`, `force`, `picker`, `log`); the pool summaries name `preset` and `prune`; the README FAQ covers schedule edits, `capacity` and the usage history; examples use `--pool-force`.

## [0.4.21] - 2026-11-22

### Added

- Schedule cap `week_before_reset` (`logins.<pool>.pool.schedules[].caps.week_before_reset`, `--pool-schedule '… week_before_reset=95'`): while a schedule applies, a member it names whose weekly reset comes at or before the schedule's end (`release_before` counted) gets this weekly cap at once, not ramped. Its room is lost at that reset before the teammate the schedule makes room for is back, so it can only help the pool. Members whose reset comes later keep their weekly cap, because their room still has to last their teammate's week. It never lowers a cap (the relax or an own member's 98 is kept), an override that sets `week` wins, a schedule naming the member beats one naming its group, a per-model window (Fable's week) gets it by its own reset, `--pool-only-week` still caps it, and the room and urgency count it while it applies. Example: a teammate's account at week 91% on Saturday, its reset 4h45m away, went from a relaxed cap of about 90 (skipped, so sessions switched to it and away as the cap crept up) to 95 at once: usable with 4% of room, first in the deadline group. `agx pool pick` says why (`weekly cap 95% (schedule weekend: resets before it ends)`), its JSON marks the cap `before_reset: true` in `timed_caps.week`, and `agx pool show` lists the schedule's `week 95 for members resetting before the end`.
- Simulator: scenario `weekend-mates-before-reset`, and rows `REC+WE-real` and `REC+WEB-real` that add the weekend schedule to every scenario without and with `week_before_reset`. On the weekend scenarios (teammates who work Monday to Friday) it cut the hours sessions waited for an account by about 5% (11.3 to 10.7 a week) and switches by 5%, served 97.5% instead of 97.3%, and left teammates' lockouts the same (0.02 h/week more). Over all 37 scenarios it cost the same (0.922 of the classic rules), switched 5% less and locked teammates out about 1% more (4.61 instead of 4.56 h/week), in large teams with teammates who also work Saturdays; the guide says how to leave such teammates out.
- Tests: table tests for every branch (resets before, at and after the end, `release_before`, a daylight-saving weekend, unknown and passed resets, levels, overrides, two schedules, per-model windows, pinned runs, sticky and `max_sessions`), invariants over random pools against the same pool without the value (a member resetting before the end is never blocked below the raised cap; one resetting after never gets it), config and flag tests, and 23 new mutants.

## [0.4.20] - 2026-11-21

### Changed

- The pool's urgency counts the room a member has before its weekly reset up to the cap it reaches at the reset, once that cap is rising (inside `week_relax_window`), instead of only the room under its cap now. A teammate's account at week 87% seven hours before its reset (cap 87.7% now) has 0.7% of room now but 8% before the reset; it used to rank last and lose that room. Whether a member is usable still goes by its cap now. The reason and `agx pool pick` say so in plain words (`8% left before its weekly cap reaches 95% at the reset in 7h (1.14%/h to use it all)`, `room 0.7% (8% by the reset)`).
- Deadline group: under the `urgency` order, members whose weekly reset is within `deadline_window` (default `24h`) and that have at least `deadline_min_room` (default 2%) of room before it go first, soonest reset first; the rest follow by urgency. Using the room that expires first loses nothing, while urgency alone could leave a member that resets sooner for one with more room that resets later. New keys `deadline_window` and `deadline_min_room`, flags `--pool-deadline-window` and `--pool-deadline-min-room`, shown by `agx pool show` and `agx pool pick` with their source and written by both presets (`classic`: `0s`). In the pool simulator (36 scenario families) the deadline group and urgency alone came out even: 0.909 and 0.908 of the classic rules' cost on average, the same worst case (1.016), each group of pools within 0.3%, and the same waste in every scenario, the recorded one included.
- A sticky session leaves its member only for the member it would actually go to (the first in order that can take another session), when that one is `sticky_leave_ratio` times as urgent. It used to compare with the first member even when that one was full, then leave for a member that was not more urgent at all.
- `needs X%/h` and the reason's rate are the room ÷ hours, never weighed by `capacity` (a Max 20x member read `needs 20%/h` for a real 1%/h); `urgency_percent_per_hour` stays the weighed order key. A rate above 0 shows at least `0.01`, never `0`.

### Added

- `agx pool pick --json` candidates carry `room_at_reset_percent`, `needs_percent_per_hour` and `deadline`; the text marks the deadline group (`resets within deadline_window`).
- Tests: invariants over thousands of seeded random pools (a sooner reset with the same room never ranks later, no pick above a cap in effect, no `needs 0%/h` with room, no ended override or schedule applies), a replay of a recorded pool (made-up names) and a mutation for every new rule. `scripts/anon-pool-snapshot.py` turns an `agx pool pick --cached --json` into such a fixture.

### Fixed

- A schedule or override that ends before a member's reset no longer counts as its cap at the reset, and a `--pool-only-week` cap holds there too. A higher weekly cap that ends before the reset makes the room above the cap that follows due when it ends (`29% left under its weekly cap of 99% before its override ends in 1h`), not at the reset days later.
- A per-model weekly window without a reset of its own limits the member's room (it blocked at its cap but was left out of the room and the order).
- The reason names the window that limits the room (`left under its fable week cap with 20h to that window's reset`) instead of calling a per-model window "its weekly cap".
- A member without a known reset picked after a full member says `its weekly reset or room is unknown` instead of `no member has a known weekly reset and room`.
- A picker command's warnings, and its `rules.accounts` caps, use the caps in effect now (schedules, overrides, the weekly relax for the warnings): a member usable at 80% six hours before its reset no longer gets `week is 80% (cap 70%)`.

## [0.4.19] - 2026-11-21

### Fixed

- A pool counted a run that had just ended as a session on its member for up to two `key_ttl`s after its last key request, so a stream of short headless runs (`agx run --login auto -p …`) made members look full of sessions that no longer existed (`10 other sessions` where `agx live list` showed 3). Only runs whose agent still runs count now. Sessions that are alive but idle still do not count (they hold no load until they ask for a key again), so `agx live list` may still show more runs on a member than `agx pool pick` counts or than `max_sessions`; the guide says so.
- `agx live list` read the whole process table once per run folder: with a few thousand run folders on a busy machine it took over two minutes. It now decides every ended run with one read, as does the pool's session count.

## [0.4.18] - 2026-11-21

### Added

- Pool schedules: `logins.<pool>.pool.schedules` are recurring windows of different caps (`name`, `days` `mon`…`sun`, `hours` `HH:MM-HH:MM` that may cross midnight, `members` by name or group `own`/`shared`, `timezone`, `caps` `short`/`week`/`week_relax_max`, `release_before`), and `timezone` is the pool's zone (IANA; omitted = local time). While a schedule applies, its caps replace the members' caps; it stops `release_before` before its window ends (default `5h` when it sets `short`, so a teammate who starts right after finds a fresh 5-hour window). A schedule naming a member beats one naming its group, cap by cap; at the same level the highest value wins. Windows follow the wall clock across daylight-saving changes. Flags: `agx login edit --pool-timezone ZONE --pool-schedule 'NAME days=sat,sun members=shared short=95'` and `--pool-schedule-remove NAME`. Guide: [schedules and overrides](docs/guides/pool-rules.md#schedules-and-overrides), which explains why to raise only the 5-hour cap on teammates' days off.
- Overrides that end: `--until TIME` makes `--pool-cap-short`, `--pool-cap-week` and `--pool-cap-week-relax` one member's caps until a time (`6h`, `2026-11-23T08:00`, `'sun 23:59'`, `18:00`, in the pool's zone), stored as `accounts.NAME.override` beside the normal caps. An override beats every schedule; once ended it is ignored and the pick says so. `--pool-clear-override NAME` ends one now; `agx pool prune --id POOL [--dry-run]` removes the ended ones.
- `agx pool pick` names a timed cap's source in each member's caps (`caps 95 (schedule weekend until Sun 19:00)/70 (default)`, `caps 95/90 (override until Sun 23:59)`), and its JSON gains `timed_caps` (kind, schedule name, end per cap) and `expired_override`. `agx pool show` lists the schedules with whether they apply now and until when, each member's override (active or ended) and the `timezone` setting.
- The pool simulator reads `timezone` and `schedules` in scenario files through the same code as config, and teammates' `workdays`. New scenarios `weekend-mates` and `weekend-mates-schedule` (teammates who work Monday to Friday, with and without a weekend schedule): with the schedule sessions waited about 5% less and got slightly more quota (97.2% instead of 97.1% served), with no 5-hour lockouts added, and somewhat more teammate lockouts by the weekly limit (0.68 instead of 0.50 hours a week).
- The binary embeds the time-zone database, so schedule zones work where the system has none.

## [0.4.17] - 2026-11-21

### Changed

- Claude Code 2.1.330 is tested: built on agentio `claude` v0.1.4 and `builtin` v0.1.3, whose tested range for Claude Code is now 2.1.323..2.1.330. `agx run`, `agx doctor` and `agx agent list` no longer warn that an installed 2.1.330 is outside the tested range.

### Fixed

- A conversation whose transcript holds a record with a missing or malformed `timestamp` (Claude Code wrote such records; 2.1.330 fixed `--resume` failing on them) is read in full: agentio used to skip that record, so a title or last prompt on it could go missing.

## [0.4.16] - 2026-11-20

### Changed

- Login pools have no strategy mode: every rule is a pool key with a default, and the defaults are the pool simulator's recommendation across solo users, small and large teams: `order` `urgency` (the member with the most room to lose per hour first, room weighed by `capacity`; `deadline` = the soonest weekly reset first), `week_relax_window` `24h` and `week_relax_max` 95 (a member's weekly cap rises to 95 over the last day before its reset; the 5-hour cap never rises), `max_sessions` 4 (each session gets its own pick, a member takes four before the next one is used), `sticky` `true` with `sticky_leave_ratio` 3, `shared_borrow_window` `48h`. The `strategy` key and `--pool-strategy` are gone (an unknown key now); `--pool-order` sets the order.
- Own members without `own_caps` or a member entry default to 5h 95% and week 98%; `defaults` is the caps of shared members (50/70).
- `agx pool show` lists every value in effect with its source (`default`, `pool`, `group` or `member`), members with their `week_relax_max` and `capacity`; `agx pool pick` prints the order, a `Rules:` line, each member's caps with their source and its urgency, and a run's dry run lists the rule values.
- A probe's per-model window at 100% no longer marks the login `limit-reached`: only the all-models windows do.

### Added

- `agx pool preset --name recommended|classic --id POOL [--dry-run]` writes a named set of rule values into the pool's block through the comment-keeping editor: `recommended` is the defaults, `classic` the rules before this release (soonest reset first, no relax, every session on one pick). Each value is an ordinary key afterwards.
- Per-model weekly windows. agx reads every `anthropic-ratelimit-unified-<window>` header of a probe (agentio v0.1.2, `claude` v0.1.3), so Fable 5.2's own weekly window (`7d_oi`) and any future one are seen with their status and `representative-claim`. A pool probes with the session's model: the run's `--model`, profile `model` or Claude's own setting (recorded in `live.jsonc` at launch), else the new `probe_models` key (`--pool-probe-model`), else the default profile's model; `agx pool pick --model` stands in for a run. Each per-model window is an extra weekly cap for that model's sessions with the same cap and relax rules, a rejected one blocks the member for that model until its reset, and the room is the least over the windows; `agx pool pick` shows them (`fable week 80%`) and names the probe model. A model the API refuses falls back to the default probe with a warning. The usage cache keeps each model's windows.
- Usage history: every answered probe adds a point (time, probe model, each window's percent and reset) to `~/.agx/cache/login-usage-history.jsonc`, at most one per member every 10 minutes, 8 days and 1200 points kept, with no extra API call. The pool log line adds the picked member's usage (`usage="5h=12 week=40 fable_week=61"`) and the probe models.
- `agx usage --json` windows carry `id`, `status` and `binding` when the source gives them.
- The pool simulator models per-model weeks (scenario key `model`, scenarios `fable-heavy-solo`, in the gate, and `fable-heavy-team`; `REC-blind` shows the 429s reading them saves), and its reference `A` is the `classic` preset written as config. Guide [How the pool chooses](docs/guides/pool-rules.md): the rules in order, every key and default, the presets, per-model windows, the usage history and the 60% shared weekly cap for heavy-use teams.

## [0.4.15] - 2026-11-20

### Added

- agx detects the kind a Claude token really is from its public prefix, since a login's `kind` is only a label in config: `oauth-token` (a setup-token, billed to the plan), `api-key` (an API key, billed per use) or `unknown`. Only the kind word is ever shown, never any part of the token, the prefix included.
- `agx login list` has a DETECTED column (`detected`, `detected_mismatch` and `detected_view` in `--json`), filled for pasted, plain and `${VAR}` tokens and for kinds a pool probe recorded; `--verify` resolves every token login (runs gopass and `$(…)` references, cost X). A kind that contradicts the login's reads `api-key (mismatch)`. `agx login show` and `agx login check` show it too.
- A login declared `oauth-token` whose token is an API key is refused (code `per-use-key`) by `agx run`, `agx new`, `agx resume` and `agx credential`, with one line naming the login. Allow it for one run with `--allow-api-key` (kept for a live run's key requests) or for the login with `logins.NAME.allow_api_key: true`. A login declared `api-key` is unchanged, and `agx login check` fails such a login without probing it.
- Login pools never pick a member whose token is a per-use API key unless that member's `allow_api_key` is set: `agx pool pick` lists it as `skip: token is an API key (billed per use); allow_api_key is off`, it is never probed, a forced or pinned one is refused, and a member found to be one while its key is handed out is recorded in the login-usage cache (`detected`) and the pool picks again.
- `agx whoami` adds the detected kind to `in use:` (`alice (detected oauth-token)`; `in_use_detected` in `--json`), recorded by `agx credential` in `live.jsonc`.
- Guide section [Is a login billed per use?](docs/logins.md#is-a-login-billed-per-use), a README FAQ entry, the example `examples/acct-login-detect`, and the agx skill text.

### Changed

- `agx run --dry-run --resolved-secrets` on a named login says `(resolved, detected KIND)`.

## [0.4.14] - 2026-11-20

### Changed

- Claude Code 2.1.328 and 2.1.329 are tested: built on agentio `claude` v0.1.2 and `builtin` v0.1.2, whose tested range for Claude Code is now 2.1.323..2.1.329. `agx run`, `agx doctor` and `agx agent list` no longer warn that an installed 2.1.328 or 2.1.329 is outside the tested range. agentio's drift check on real 2.1.328 and 2.1.329 homes found no new transcript, settings or session shape.

## [0.4.13] - 2026-11-20

### Added

- opencode is a built-in agent (agentio `opencode` v0.1.0, tested with opencode 1.18.30). It shows in `agx agent list`, `agx agent show --id opencode`, `agx doctor` (binary on PATH, tested range) and in the known-agents list of an unknown-id error. A profile can use it (`"agent": "opencode"`, home `~/.local/share/opencode` or another data dir); a non-default home is selected with `XDG_DATA_HOME` set to the folder that contains the `opencode` data dir. `--model`, `--prompt`, `--headless` (`opencode run --format json`) and resume (`--session ID`) work; `--autonomy full` becomes `--auto`, `default` adds nothing, and `read-only`, `ask` and `accept-edits` are refused (exit 125) because opencode expresses them only as permission rules in `opencode.json`. `agx conversation list` reads the sessions opencode kept before 1.2.0 (newer ones live in its `opencode.db`, not read yet). opencode has no plan usage, token login or live login, each reported with its reason.
- Config-defined agents can match an npm install run through an interpreter: `agents.<agent>.spec.process.script_basenames`, `script_contains` and `interpreters` (absent: node, nodejs, bun, deno), in the config schema and the config reference.
- `agx agent show` and `agx agent list` list agentio's new capabilities: `process-sessions`, `stop-planner`, `turn-files` and `hooks`, each with its cost and, where missing, the agent's reason.

### Changed

- Built on agentio v0.1.1 (root, `claude`, `codex`, `gemini`, `pi`, `builtin`) and `opencode` v0.1.0. Process matching now also tests the raw command line and ignores a Windows `.exe`/`.cmd`/`.bat` ending, and an `npm install` of an agent package is no longer taken for the agent.

## [0.4.12] - 2026-11-19

### Added

- `--pool-only NAME` pins one pool member with its caps enforced, on `agx run`, `agx new`, `agx resume`, `agx live use`, `agx pool pick` and `agx login token`: every key comes from that member while the pool's rules allow it (its caps, the 5-hour cutoff, `enabled`, its status), and no key while they do not, so Claude's request fails with one line (`carol: week is 70% (cap 70%)`, exit 1, `auto-pick`) instead of switching to another member or going over the cap; it starts working again by itself once usage is under the cap. The pool's `force` and its picker do not apply to a pinned run. `--pool-only-short N` and `--pool-only-week N` lower that member's caps for the run or call only (a value above its own cap is refused). `--pool-only` with `--pool-force` is refused (exit 2; 125 from a launch), as are a name that is not a member and, at launch, a disabled member. `agx live use --id RUN --pool-only NAME` pins a running session, `--login POOL` clears the pin, and the run keeps it in `live.jsonc` (`pool_only`, `pool_only_short`, `pool_only_week`, `no_key`). `agx whoami` and `agx live show` add `only: NAME (caps enforced)`, and `in use: none (NAME over cap: …)` while it is blocked (`--json`: `only`, and `no_key` on live runs). The dry run shows the pin and the member's effective caps, each with its source. A pinned pick's `picked_by` is `only`.

## [0.4.11] - 2026-11-19

### Changed

- `agx login pick` is now `agx pool pick`, in a new `agx pool` group: `login` names a login (a noun), and picking applies to pools only. Same flags, output and exit codes. `agx login pick` is an unknown command (exit 2) whose hint names `agx pool pick`; there is no alias. A pool command given a login that is not a pool says `pool pick is for pool logins; login NAME is KIND` (or `pool show …`) with the hint `agx pool list`. Pools are still created and changed with `agx login add --kind pool` and `agx login edit --pool-…`, and `agx run --login auto` is unchanged.

### Added

- `agx pool list`: every pool login with its agents, own and shared members, force and picker, as a table or `--json`.
- `agx pool show --id NAME`: one pool's full settings (members with their caps and enabled state, force, defaults, borrow window, cutoff, `usage_max_age`, `key_ttl`, picker, log), each with its source: `config`, `defaults` (a member cap from the pool's defaults) or `default`; `--json` too.

## [0.4.10] - 2026-11-19

### Fixed

- `agx config set` accepts every scalar the config schema allows at the key: a number (`--key logins.auto.pool.accounts.alice.short --value 95` was refused with `is a float64, not a scalar`), an integer, `true`/`false`, a string, and `null` only where the key takes it (a pool's `force` does; a cap does not). The value is typed by the schema at the key, never by the Go type or the value already in the file, so a key that is not in the file yet works too, such as a cap on a member entry that does not exist. Digits on a string key stay a string; a quoted value (`'"null"'`) is a string. A wrong value is refused naming what the key takes (`--key logins.auto.pool.accounts.alice.short takes a number from 0 to 100, not "101"`, `takes one of: plan, api`, `takes an integer`), never a Go type name, and nothing is written. A typed agent block key (`profiles.work.claude.effort`) can be set too.
- `agx config show` lists a pool's caps and cutoff (number values were left out).

### Added

- Pool settings as flags on `agx login add --kind pool` and `agx login edit`, so no pool number needs a hand edit: `--pool-cap-short NAME=N` and `--pool-cap-week NAME=N` (a member's own caps; `NAME=` removes one), `--pool-disable NAME` and `--pool-enable NAME`, `--pool-default-short N`, `--pool-default-week N`, `--pool-short-cutoff N`, `--pool-borrow-window DUR`, `--pool-usage-max-age DUR`, `--pool-key-ttl DUR` and `--pool-picker CMD`; an empty value removes the key so its default applies, and a member entry, `accounts`, `defaults` or `picker` block left empty is removed. Each changed key prints its value before and after, as `agx profile edit` does; `--dry-run` prints the changes and writes nothing; flags that match the file print `no change` and write nothing. A cap outside 0 to 100 (`NaN` included), a member the pool does not list, `--pool-disable` and `--pool-enable` for one member, a bad or negative duration and a `--pool-key-ttl` under `1s` are refused before anything is written. `--json` adds `changes` and `written`.
- The published config schema states the pool's ranges: every cap and the cutoff is a number with `minimum` 0 and `maximum` 100, and caps, the cutoff and `enabled` are never `null`, so an editor flags them as you type and `agx config check` reports them at their line.

## [0.4.9] - 2026-11-19

### Added

- `agx skill` prints a Claude Code skill (`SKILL.md`) that teaches an agent session how to drive agx: when to use it, how agx works (profiles, logins, login pools, the resolution chain, `--dry-run`, `--json`/`--field`, exit codes), then every visible command with its descriptions, examples and flags, generated from the binary's own command tree and stamped with its version. `agx skill --install` writes it to `~/.claude/skills/agx/SKILL.md` (folder 0755, file 0644), backing up an existing file to `SKILL.md.bak-<timestamp>`; `--dir` chooses another skills folder. `agx help --json` now also carries each command's `long` and `example`.

## [0.4.8] - 2026-11-19

### Added

- Login pools can be overridden at every level: `--pool-force MEMBER` on `agx run`, `new` and `resume` forces one member for every key of that run (kept in the run's `live.jsonc`; `agx live use` ends it), and on `agx login pick` and `agx login token` for one call; `agx live use --id RUN --login MEMBER` pins a running pool session and `--login POOL` hands it back to the pool's rules; `--login MEMBER` and `AGX_LOGIN` bypass or choose the pool like any login. Who decides a key, first match wins: a run's `--pool-force`, the pool's `force`, its picker, the built-in rules.
- A pool's own picker: `logins.<name>.pool.picker.command` (and `picker.timeout`, default `10s`) runs at every key request with the members and their usage as JSON on stdin (version 1, never a token) and prints one member's name. A failure (a non-zero exit, a timeout, no line, extra lines, a name that is not a member) falls back to the built-in rules with a warning.
- A dry run on a pool shows each pool decision with its source: the members, who picks (`--pool-force`, the pool's `force`, its `picker` or the built-in rules), `key_ttl`, `usage_max_age`, the borrow window, the cutoff, the default caps (each `config logins.NAME.pool.KEY` or `default`) and the pick from the cache.
- The pool rules are proven three ways: example tests for every rule, edge and config mistake; randomised tests against a second, independent implementation of the rules with invariants (seeded, replayable); and `task mutation` (opt-in, not in `task check`): breaks the pool's rules and validation on purpose 46 ways on a temporary copy and fails unless the tests catch every break.
- `agx login pick` takes `--time-format`, `--duration-format`, `--tz` and the global `--date-format`, as `agx usage` does, and a hidden `--now` to read an old cache; `--max-age 0` probes every member.
- `agx usage --duration-format truncate|round|minutes` and the config key `usage.duration_format`: how a reset a day or more away reads. `truncate` is the default and unchanged ("1 d 2 hr"); `round` rounds to the nearest hour ("1 d 3 hr" for 1 d 2 hr 52 min); `minutes` keeps the minutes ("1 d 2 hr 52 min"). Another value is refused (exit 2) with the list.

- `agx whoami` inside a pool or `--live-login` session shows `login:  auto (pool)`, `in use:` (the login or member whose key the agent got last) and `next:` when a switch is pending; `--json` adds `login_kind`, `in_use` and `next`. Inside Claude, `! agx whoami` answers "which account is this session on?", which /status (it says apiKeyHelper) and Claude's own guess (the keychain login) cannot.

### Changed

- `agx whoami` in a live session prints `in use:` and `next:` lines instead of the single `live: started on …` line.
- `agx login pick` prints `Pool: NAME (AGENT)`, then the stand-alone selector's report line for line: `Use: NAME (GROUP)` (or `(FORCED, ignoring rules)` with an indented `warning:` line per ignored rule), the reason, `warning:` lines, `Source: live agx result` or `cache (25s old)`, then `Candidates (ready accounts in pick order):` with one `- NAME [GROUP] …` line per member (`reset passed` for stale data, `reset unknown` without one). Its `--json` carries the selector's fields in snake_case (`room_percent`, `hours_to_reset`, `rank` null unless ready, `picked_by`). `--force` is renamed `--pool-force`. On a login that is not a pool it says pick is for pool logins and which agents can have one today, from their capabilities. The dry run's first pool row names the agent (`auto (claude): own …`).
- Pools are strict: `"force": ""` and an explicit `null` for a cap, the cutoff or `enabled` are config errors; a reading whose usage is not a finite number blocks the member (`week usage is unreadable`) instead of passing its cap; an unreadable weekly reset is noted and sorts as unknown; `pool.Select` refuses a selection without a clock (`ErrBadNow`).

### Fixed

- A pool member that is disabled and has no cached reading lists both reasons (`disabled in config`, `no usage reading`), as the selector did; a reading exactly `usage_max_age` old is probed again; a failed probe is no longer cached, so the next key request asks again. The pool log has one line for every pick, a failed one included (`picked=null`, `error=…`), with `by=` (rules, force or picker).

## [0.4.7] - 2026-11-19

0.4.7 was released before its tests were complete; 0.4.8 completes it (the full test port, the overrides and picker, the strict config and the selector's report) and is the version to use.

### Added

- Login pools: a login of kind `pool` (Claude Code only) lists your own logins (`own`, used up almost fully) and teammates' shared ones (`shared`, borrowed up to their caps), with per-member caps, a borrow window, a 5-hour safety cutoff and an optional `force`, as `logins.<name>.pool` in `config.jsonc`. Each time Claude asks for a key, agx picks one member and hands out its token: usable members only (every reason a member is skipped is listed), your own first plus teammates' accounts whose weekly reset is within `shared_borrow_window` (48h), soonest weekly reset first. `agx run --login auto` (or a profile, agent or folder bound to the pool) is always a live run, with `apiKeyHelper` running `agx credential` and `CLAUDE_CODE_API_KEY_HELPER_TTL_MS` from the pool's `key_ttl` (60s); `agx live use --login MEMBER` pins one member for a run. Guide: [Share a pool of Claude accounts](docs/guides/login-pool.md).
- `agx login pick --id POOL` prints the pick, the rule that chose it and every member (`#N READY`, `WAIT`, `skip:` with reasons, use, reset, room), with `--json`, `--cached`, `--max-age` and a one-run `--force`; it never prints a token. Exit 0 when a member is picked, 1 with error code `auto-pick` when none is usable.
- `agx login token --id POOL` prints the picked member's token; `agx login add --kind pool --pool-own NAME --pool-shared NAME` and `agx login edit --pool-own`, `--pool-shared`, `--pool-force`.
- The members' usage comes from one token probe each, kept in `~/.agx/cache/login-usage.jsonc` (0600, written atomically, shared by every session) and reused while younger than the pool's `usage_max_age` (60s); a probe that fails for a passing reason falls back to the cached reading with a warning on stderr. An optional `log` file gets one line per key request (time, pick, source; never a token).
- The public package `github.com/ubgo/agx/pool` holds the selection rules as a pure function.

### Changed

- `agx login remove` refuses a login a pool lists as a member; `--cascade` also drops it from the pool. `agx usage --all-logins`, `--auto-login` and `agx login check` leave a pool out (it has no token to probe; its members are logins of their own). `--auto-login` keeps its own rule (most headroom, once at launch); [Let agx pick by headroom](docs/guides/auto-pick.md) compares the two.

## [0.4.6] - 2026-11-19

### Changed

- `agx login token` prints every error as exactly one line on stderr, without hint lines, and leaves stdout empty: an unknown login, an `api-key-helper` login, a missing `--id`, a reference that does not resolve, and the refusal of a terminal, which now reads `stdout is a terminal; pipe it (| pbcopy) or add --reveal`. `--json` and `--field` are refused the same way instead of with a JSON envelope on stdout. Exit codes are unchanged.

## [0.4.5] - 2026-11-19

### Fixed

- A dry run on an `api-key-helper` login (or a `--token-ref` of that kind) lists the settings key the helper adds, `settings apiKeyHelper … from login NAME`, and the 0600 settings file it goes in, as a `--live-login` run does. It showed only the `--settings` file on the command line before. Keys only: the helper command is never shown.

## [0.4.4] - 2026-11-19

### Added

- `agx login token --id NAME` prints one login's token (the value and a newline on stdout, nothing else) for a pipe or a Claude Code `apiKeyHelper`: `--helper-command 'agx login token --id work-key'` makes any agx login the helper. It resolves the stored value or reference and never refreshes a token; stdout on a terminal is refused unless `--reveal`, `--json` and `--field` are refused, and an `api-key-helper` login is refused (agx does not run its command). Every other output still shows `[redacted]`.

## [0.4.3] - 2026-11-18

### Changed

- First public release of github.com/ubgo/agx. Test fixtures use placeholder login names.

## [0.4.2] - 2026-11-18

### Changed

- The human output is agx v0.3's again (the owner's reference look): `agx usage` prints the claude.ai-style bars (bold account header, `█`/`░` bars, a `Weekly limits` heading, `resets in 2 hr 50 min`), and `--table` has v0.3's columns `#`, `LOGIN` (`PROFILE` for homes), `PROVIDER`, `ACCOUNT`, `5H USED`, `5H RESETS`, `WEEKLY USED`, `WEEKLY RESETS`, `RESET DAY`, `RESETS ON`, a pair per model window, `LEFT`, `STATUS`, with the `Weekly resets:` summary and failed rows' full reasons under it; `#` is the login's (or home's) place in the config file and stays under `--sort`. `--plan` adds v0.3's plan table.
- `agx profile list` lists profiles in the file's order with v0.3's columns (`*` marks each agent's default, `ACCOUNT` and `STATE` from the login on disk); `agx login list` and `login check` follow the file's order; `agx doctor` prints one line per check (`✓`, `·`, `!`, `✗`) with its fix below; `agx session list` shows `LAST ACTIVITY` as "3 min ago" and the root on stderr; `agx conversation list` and the resume picker print v0.3's one-line rows (when, agent, profile, title, folder, id prefix); `agx whoami` prints `label:  value` lines; empty `login list` and `project list` say how to add one.
- `--color` now also colours the human output on stdout, decided per stream: bold headers, dim indices and sources, blue/amber/red statuses, coloured usage bars; `auto` only on a terminal and without `NO_COLOR`, `always` forces, `never` and `--json` stay plain.
- `agx usage --json` rows carry `index`, `plan_label` and, for homes, the `account` email read from disk.
- The usage table's `STATUS` cell holds only the status words (`expired`, `limit reached`, `rejected`), as v0.3's did; every row's reason is a `  name: reason` line under the table.
- Messages no longer carry library prefixes: `agentio: login expired at …` reads `login expired at …`, `--option sandbox: agentio: invalid launch option` reads `--option sandbox: invalid launch option`, in errors, warnings, hints, usage reasons, doctor findings and `--json` alike. Agent names (`codex: autonomy accept-edits: …`) stay.

### Fixed

- Every printed clock time rounds to the nearest minute, the same in every column, mode and `--date-format` (a reset at 22:19:50 reads `22:20` everywhere, as in v0.3); durations keep v0.3's rule.
- The shell layer survives your own aliases and functions: bash and zsh parse its definitions with alias expansion off (restored right after), so `alias do=…`, `alias then=…` or `alias fi=…` no longer break the whole layer at load, and its loops are gone; every shell calls the commands it runs as `builtin cd`, `builtin printf`, `command rm`, `command mktemp`, `command hostname` (PowerShell: module-qualified cmdlets), so an alias or function named `cd`, `printf` or `rm` is never run instead.

### Added

- `agx usage --time-format relative|day|absolute|both` and the config key `usage.time_format` (default `relative`). `both` keeps the duration and adds the clock time: `3 hr 10 min (22:20)`, with the weekday when the reset is not today (`1 d 4 hr (Thu 23:30)`) and the date when it is more than six days away, in the bars, the table and the per-model columns.
- A date and time format of your own: the global flag `--date-format` and the config keys `date_format` (every screen that prints a date) and `usage.date_format` (`agx usage` only, first). Presets `iso`, `short`, `long` (usage's default), `us`, or tokens `YYYY MM MMM DD D ddd dddd HH H hh h mm ss a A` with words in `[brackets]`; it writes the clock and date parts of `day`, `absolute`, `both` and `RESETS ON`, table timestamps and `conversation show`. An unknown token or an empty value is refused (exit 2) with the token list.

## [0.4.1] - 2026-11-18

agx v0.4.1 is the first release of a complete rewrite of `github.com/khanakia/agx` v0.3 under the new module `github.com/ubgo/agx`, built on [agentio](https://github.com/ubgo/agentio) v0.1.0 and [textdata](https://github.com/ubgo/textdata), with no backward compatibility. See [Coming from v0.3](docs/coming-from-v0.3.md).

### Added

- Built-in support for Claude Code, OpenAI Codex, Gemini CLI and pi, plus any agent described in config under `agents.<agent>.spec`.
- A typed JSONC config (`~/.agx/config.jsonc`) checked on every load, with unknown keys and wrong types reported at their line and column; writes keep comments and layout under a cross-process lock; a published schema for editor completion.
- One resolution chain for agent, profile, home, login, binary, folder and args, with `--dry-run` printing every decision and its source and a stderr note whenever something other than a flag decided.
- Launching commands `run`, `new` and `resume` that exec into the agent on macOS and Linux, with one run folder per launch and `AGX_RUN_*` variables in the agent's environment.
- Per-launch options for every agent: `--model`, `--prompt`, `--add-dir`, `--autonomy` with `--consent`, `--headless`, typed `--option`, `--setting` with file or inline delivery, `--env`, `--no-env`, `--env-file`, `before_run` scripts, and raw args after `--`.
- Named logins (`oauth-token`, `api-key`, `api-key-helper`) from references (`${gopass:…}`, `$(…)`, `${VAR}`), plain values or a 0600 token store; `AGX_LOGIN` and `AGX_LOGIN_<AGENT>`; strict expansion that never yields an empty or unresolved secret.
- Per-agent folder bindings (`agx project`), profiles with discovery on request (`agx profile list --discovered`, `agx profile import`), session folders (`agx session`), conversations (`agx conversation`), plan usage across homes and logins (`agx usage`), live login switching for Claude (`agx live`), `agx doctor` and `agx clean`.
- A shell layer for zsh, bash, fish and PowerShell: `cd` after `new` and `resume`, per-terminal logins, and config aliases as shell functions.
- One JSON envelope for every command with `--field` path selection, stable `error.code` values, documented exit codes, and `agx help --json` generated from the parser's declarations.

### Changed

- `--color` is validated and honoured: agx colours its own error line red and warning lines yellow on stderr (`auto` when stderr is a terminal and `NO_COLOR` is unset or empty, `always`, `never`); stdout and `--json` are never coloured, and any other value is refused (exit 2).
- A flag that takes one value, given twice, is refused with `--agent given twice (gemini and pi); pick one` (exit 2; 125 on a launching command), even when both values are equal.
- Launch output redacts by a value's source (a login token, a reference, an env file, `tokens.jsonc`, an agent's credential variable) and by the value wherever else it appears, never by a variable's name: a literal such as `CLAUDE_CODE_API_KEY_HELPER_TTL_MS=10000` or `MY_SERVICE_TOKEN=abc` is shown as written, and `agx doctor` flags a literal profile `env` value whose name looks secret.
- Keys of one concern from one input launch together: a profile with Claude's `print` and `output_format`, or `--option print=true --option output_format=json`, gives `claude -p --output-format json`; a contradiction inside one input is refused with the agent's reason.
- `settings` means agx's settings only: `--option settings=…` is refused and points at `--setting`; the valid-keys list no longer offers it.
- A raw `--settings` (after `--`, in profile `args`, agent default args or `extra_args`) is merged into agx's settings instead of replacing them: agx reads the value (inline JSON or a JSONC file, a relative path from the launch folder), deep-merges it over the profile and `--setting` keys (your keys win; objects merge, anything else replaces; several values merge in order), takes it out of the args and passes exactly one `--settings`, even when it has no settings of its own. Claude keeps only the last `--settings` wholesale, so the old "raw --settings wins: … not applied" behaviour silently disabled a live-login helper. The dry run sources each raw key `from raw --settings`; a missing or invalid file is an error naming it (line:col for bad JSONC); a raw `apiKeyHelper` with `--live-login` is refused (exit 125).
- `agx resume --limit 0` means no cap, as in `agx conversation list`; a negative value is refused.
- A shell layer made with `--config X` passes it on every call it makes, aliases included; a `--config` the user types wins.
- Alias names and words are checked on every config load: a name or word the shell layer cannot define is refused at its line and column.
- A config-defined agent whose spec has `token_env` takes token logins (`agx login add --agent mycli`, `--login`, `--token-ref`) for the kinds it names; the token goes into the variable `token_env` names, redacted in output.
- A Claude block's `extra_args` combine with other raw args, placed before them (later wins), instead of being refused.
- A leading `~` is expanded in the options agentio marks as paths (profile block, `--option`, and after their flags in profile and agent default args); everything else, and args after `--`, stays as written.
- A searched folder is a home only when it holds a file distinctive of the agent: `settings.json` alone no longer makes a folder a Claude, Gemini CLI and pi home at once.
- An agent's refusal of its own options (`--resume and --continue are exclusive`) is a usage error, not `io`.
- `agx credential` (the live-login key helper Claude Code runs) fails with exactly one stderr line, the line Claude shows in `/status`: a hint is folded into it (`(try: agx login check --id NAME --no-probe)`), and it names the login and the reference but never what a secret store or a command printed on stderr. It still never prints an empty value: an empty, whitespace-only, multi-line or unresolvable token exits non-zero with nothing on stdout, because Claude Code stops the session after three failed tries with no fallback to the home's own login.
- A missing gopass entry reads `gopass:REF is not in the gopass store` instead of the plugin's nested error text.
- The live-login guide says when a switch applies (the next key refresh, or at once after a 401; the first request after a timed refresh may still use the old key), where agx sets the refresh interval and why, and that a failing helper stops the session.

### Fixed

- `--resolved-secrets` without `--dry-run` was silently ignored; it is now refused (exit 125) and nothing starts.
- `--field data.*.KEY` on an empty list accepted any key; the path is now checked against the fields the command declares.
- A profile settings type error now names the key's file, line and column (`config.jsonc:32:86: profile typo settings cleanupPeriodDays: expected int`).
- Agent errors no longer carry a doubled agent prefix (`claude: claude: …`).
- `agx resume` on a config-defined agent searched nothing and said "not found"; it now refuses up front with the agent's reason (`mycli cannot resume conversations: …`, exit 125).
- `agx config init` on an existing file names it in the `~` form.
- `agx login add --provider nope` answered as if no provider was given; it now says the provider is unknown and lists the known ones.
- The attribution gate no longer trips on pi's real `github-copilot` provider name.
- A Codex dry run with `codex_profile` no longer carries the note `--profile conflict with a legacy profile not checked (no config given)`: the home's `config.toml` is checked.

### Documentation

- A learning path and a "start from your goal" table at the top of `docs/README.md`, and a feature index (`docs/reference/features.md`) that points every command, flag, config key, environment variable and exit code at the guide section and the examples that show it.
- Sixteen task guides under `docs/guides/` (a second account, auto-pick, plan usage, live login, folder bindings, shared homes, run folders, autonomy, raw args, headless runs, conversations, session folders, agents, a custom agent, doctor, scripting), and the existing guides and command reference rewritten to one shape: what and when, before you start, steps, real output, pitfalls, related links.
- Nine decision guides under `docs/choosing/`: which login kind, a second account, where to set the profile and login, which way to pass something to an agent, settings as a file or inline, usage live or cached (Claude Code 2.1.323 and later no longer write a cached reading), continuing on another account, built-in or config-defined agent, and the shell layer.
- 52 runnable example folders under `examples/`, each a scripted session run by the test suite on a fake machine; docs show their output through snippet markers that a gate keeps equal to the files, so every output in the docs is what agx prints.
- An architecture diagram (`docs/assets/architecture.svg`).
- What is redacted, colour, the repeated-flag refusal, `--resolved-secrets` without `--dry-run`, `--field` on an empty list, settings errors with line and column, headless keys together, `--option settings`, resume of a config-defined agent, `--limit 0`, a shell layer made with `--config`, alias checks at load, pi's `--provider` refusals, token logins for a config-defined agent, `extra_args` with raw args, `~` in path options and home markers for searched folders, each with an example session or a troubleshooting entry.

### Removed

- Everything specific to v0.3: positional arguments, `-p auto` and `--login home`, profile discovery at run time, `config.yaml` and `tokens.yaml`, and the v0.3 JSON envelope.
