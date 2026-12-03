package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ubgo/agentio"

	"github.com/ubgo/agx/internal/run"
)

// runLive is one run folder's liveness and its reason (runLiveness).
type runLive struct {
	liveness agentio.Liveness
	reason   string
	// pid is the process the run was followed to when its recorded
	// process has ended but another one carries its AGX_RUN_ID
	// (followRuns); 0 = the recorded process.
	pid int
}

// runsLiveness decides the liveness of many run folders with one read of
// the process table: a run whose process is gone (or whose pid now
// belongs to a later process) is ended at once, and only the rest get
// runLiveness's full check (a start environment read). Checking each
// folder on its own read the whole table once per folder: with a few
// thousand run folders on a busy machine agx live list took minutes.
// When the table cannot be read every folder gets the full check.
//
// A live-login run whose process ended is then followed (followRuns):
// when another process of its agent carries its AGX_RUN_ID, the run is
// alive as that process.
func (a *App) runsLiveness(ctx context.Context, folders []run.Folder) map[string]runLive {
	out := make(map[string]runLive, len(folders))
	var refs []agentio.ProcessRef
	var idx []int
	for i, f := range folders {
		if f.RecordErr == nil && f.Record.PID != 0 {
			refs = append(refs, agentio.ProcessRef{PID: f.Record.PID, Start: f.Record.StartedAt})
			idx = append(idx, i)
		}
	}
	if len(refs) > 0 {
		if lives, err := a.d.Host.ProcessesAlive(ctx, refs); err == nil {
			for j, l := range lives {
				if l == agentio.LivenessEnded {
					out[folders[idx[j]].ID] = runLive{liveness: agentio.LivenessEnded, reason: reasonEnded}
				}
			}
		}
	}
	var ended []run.Folder
	for _, f := range folders {
		if _, done := out[f.ID]; !done {
			l, reason := a.processLiveness(ctx, f)
			out[f.ID] = runLive{liveness: l, reason: reason}
		}
		if out[f.ID].reason == reasonEnded && f.Record.LiveLogin {
			ended = append(ended, f)
		}
	}
	recorded := make(map[string]int, len(ended))
	for _, f := range ended {
		recorded[f.ID] = f.Record.PID
	}
	for id, pid := range a.followRuns(ctx, ended) {
		out[id] = runLive{liveness: agentio.LivenessAlive, reason: fmt.Sprintf(reasonFollowed, pid, recorded[id]), pid: pid}
	}
	return out
}

// runLiveness is runsLiveness for one run folder.
func (a *App) runLiveness(ctx context.Context, f run.Folder) (agentio.Liveness, string) {
	l := a.runsLiveness(ctx, []run.Folder{f})[f.ID]
	return l.liveness, l.reason
}

// reasonFollowed is the reason of a run followed to another process.
const reasonFollowed = "running as pid %d; the agent moved there from pid %d"

// followStartSlack is how much earlier than a run's recorded start a
// process may have started and still be that run's (clock and rounding
// differences between the record and the process table).
const followStartSlack = 2 * time.Second

// followRuns finds, for live-login runs whose recorded process has
// ended, a running process of the same agent that carries the run's
// AGX_RUN_ID in its start environment, and returns run id -> that pid.
//
// Why: an agent can move a session to a process of its own. Claude Code's
// background mode (claude attach, its --bg-pty-host) ends the process agx
// started and runs the conversation in a new one, which inherits the
// environment, keeps the settings file and so keeps asking agx credential
// for keys. Counted as ended, the run could not be switched (agx live use)
// and agx clean would delete the folder its key requests need.
//
// Candidates are processes started no earlier than the run, whose command
// line names the run's agent binary (its file name, e.g. "claude"), so a
// shell or server the agent left behind with the variable in its
// environment does not keep the run alive. One process-table read and
// one environment read for all of them; any failure follows nothing (the
// runs stay ended, as before).
func (a *App) followRuns(ctx context.Context, folders []run.Folder) map[string]int {
	out := map[string]int{}
	if len(folders) == 0 || a.d.Host.Processes == nil {
		return out
	}
	byID := make(map[string]run.Folder, len(folders))
	earliest := time.Time{}
	var names []string
	for _, f := range folders {
		byID[f.ID] = f
		if earliest.IsZero() || f.Record.StartedAt.Before(earliest) {
			earliest = f.Record.StartedAt
		}
		names = append(names, agentName(f.Record))
	}
	procs, err := a.d.Host.Processes.Processes(ctx)
	if err != nil {
		return out
	}
	self := os.Getpid()
	var pids []int
	starts := map[int]time.Time{}
	for _, p := range procs {
		if p.PID == self || p.PID <= 1 || (!p.Start.IsZero() && p.Start.Before(earliest.Add(-followStartSlack))) {
			continue
		}
		if !namesAgent(p, names) {
			continue
		}
		pids = append(pids, p.PID)
		starts[p.PID] = p.Start
	}
	if len(pids) == 0 {
		return out
	}
	envs := a.processEnvs(ctx, pids)
	prefix := run.EnvRunID + "="
	for pid, env := range envs {
		for _, e := range env {
			id, ok := strings.CutPrefix(e, prefix)
			if !ok {
				continue
			}
			f, want := byID[id]
			if !want || (!starts[pid].IsZero() && starts[pid].Before(f.Record.StartedAt.Add(-followStartSlack))) {
				continue
			}
			if _, seen := out[id]; !seen || pid > out[id] {
				// Several processes of one run (a host and the session it
				// hosts): the newest pid is the session, as a rule.
				out[id] = pid
			}
		}
	}
	return out
}

// agentName is the file name of a run's agent binary without an
// extension ("claude"), else the agent id.
func agentName(r run.Record) string {
	if r.Binary == "" {
		return r.Agent
	}
	b := filepath.Base(r.Binary)
	return strings.TrimSuffix(b, filepath.Ext(b))
}

// namesAgent reports whether a process's command line names one of the
// agent binaries (a substring: "claude" matches ".../claude.exe").
func namesAgent(p agentio.Process, names []string) bool {
	line := p.CommandLine
	if line == "" {
		line = p.Exe + " " + strings.Join(p.Argv, " ")
	}
	for _, n := range names {
		if n != "" && strings.Contains(line, n) {
			return true
		}
	}
	return false
}

// processEnvs reads the start environment of each pid: one batch read
// when the host's lister has it, else one read per pid; a pid whose
// environment is unreadable is left out, and no reader at all is an
// empty map.
func (a *App) processEnvs(ctx context.Context, pids []int) map[int][]string {
	if r, ok := a.d.Host.Processes.(agentio.ProcessEnvBatchReader); ok {
		envs, err := r.EnvBatch(ctx, pids)
		if err != nil {
			return map[int][]string{}
		}
		return envs
	}
	out := map[int][]string{}
	r, ok := a.d.Host.Processes.(agentio.ProcessEnvReader)
	if !ok {
		return out
	}
	for _, pid := range pids {
		if env, err := r.Env(ctx, pid); err == nil {
			out[pid] = env
		}
	}
	return out
}
