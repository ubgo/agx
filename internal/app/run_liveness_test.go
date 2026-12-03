package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ubgo/agentio"
	"github.com/ubgo/agentio/agenttest"

	"github.com/ubgo/agx/internal/run"
	"github.com/ubgo/agx/live"
)

// livenessNow is the clock of the liveness tests.
var livenessNow = time.Date(2026, 11, 21, 19, 13, 0, 0, time.UTC)

// livenessApp is an App on flagConfig (pool auto: own alice and bob,
// shared carol) with the given process table and the clock at
// livenessNow.
func livenessApp(t *testing.T, procs *agenttest.FakeProcesses) *App {
	t.Helper()
	h := agenttest.NewHost(t, agenttest.WithProcesses(procs), agenttest.WithNow(func() time.Time { return livenessNow }))
	agenttest.WriteFile(t, h.UserHome, ".agx/config.jsonc", flagConfig)
	lookup := func(name string) (string, bool) {
		if name == "AGX_CONFIG_DIR" {
			return filepath.Join(h.UserHome, ".agx"), true
		}
		return "", false
	}
	return New(Deps{Host: h, Lookup: lookup, Cwd: h.UserHome})
}

// writeRun writes run folder id with its record (pid, start) and a live
// state on pool auto using member, which asked for a key at inUseAt.
func writeRun(t *testing.T, a *App, id string, pid int, start time.Time, member string, inUseAt time.Time) {
	t.Helper()
	dir := run.Dir(a.paths.Runs, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	rec, _ := json.Marshal(run.Record{ID: id, PID: pid, StartedAt: start, Agent: "claude", Login: "auto", LiveLogin: true})
	st, _ := json.Marshal(live.State{RunID: id, Agent: "claude", StartLogin: "auto", InUse: member, InUseAt: inUseAt})
	for name, b := range map[string][]byte{run.RecordFile: rec, run.LiveFile: st} {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestPoolLoadSkipsEndedRuns: a run that asked for a key a moment ago
// but whose agent has ended (a short headless run) is not a session on
// its member; the live ones are, and the process table is read once for
// all the ended ones.
func TestPoolLoadSkipsEndedRuns(t *testing.T) {
	start := livenessNow.Add(-time.Hour)
	procs := &agenttest.FakeProcesses{List: []agentio.Process{{PID: 100, Start: start}, {PID: 101, Start: start}, {PID: 300, Start: livenessNow}}}
	a := livenessApp(t, procs)
	recent := livenessNow.Add(-10 * time.Second)
	writeRun(t, a, "20261121-120000-aaaa", 100, start, "alice", recent)
	writeRun(t, a, "20261121-120001-bbbb", 101, start, "alice", recent)
	for i := range 20 {
		// Ended: the pid is gone, or now belongs to a later process.
		pid := 200 + i
		if i == 0 {
			pid = 300
		}
		writeRun(t, a, fmt.Sprintf("20261121-1201%02d-c%03d", i, i), pid, start, "bob", recent)
	}
	cfg, err := a.Config()
	if err != nil {
		t.Fatal(err)
	}
	load, _, _ := a.poolLoad(context.Background(), "auto", cfg.Config.Logins["auto"], "", livenessNow, func(w string) { t.Error(w) })
	if load["alice"] != 2 || load["bob"] != 0 {
		t.Errorf("load %v, want alice 2, bob 0", load)
	}
	// One table read for the batch, one more per live run's full check,
	// one to follow the ended live runs (followRuns).
	if procs.TableReads > 4 {
		t.Errorf("%d process-table reads for 22 runs", procs.TableReads)
	}
}

// TestLiveListOneTableRead: agx live list decides every ended run with
// one process-table read, not one per run folder.
func TestLiveListOneTableRead(t *testing.T) {
	start := livenessNow.Add(-time.Hour)
	procs := &agenttest.FakeProcesses{List: []agentio.Process{{PID: 100, Start: start}}}
	a := livenessApp(t, procs)
	writeRun(t, a, "20261121-120000-aaaa", 100, start, "alice", livenessNow)
	for i := range 50 {
		writeRun(t, a, fmt.Sprintf("20261121-1100%02d-e%03d", i, i), 500+i, start, "bob", start)
	}
	runs, err := a.LiveList(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].ID != "20261121-120000-aaaa" || runs[0].InUse != "alice" {
		t.Errorf("live runs %+v", runs)
	}
	// The batch, the live run's full check, and one read to follow the
	// 50 ended live runs: never one per run.
	if procs.TableReads > 3 {
		t.Errorf("%d process-table reads for 51 runs", procs.TableReads)
	}
	// A table that cannot be read leaves every run to the full check:
	// none is called ended without evidence.
	procs.Err = os.ErrPermission
	runs, err = a.LiveList(context.Background(), "")
	if err != nil || len(runs) != 51 {
		t.Errorf("unreadable table: %d runs, %v", len(runs), err)
	}
}

// TestLiveRunFollowedToNewProcess: an agent that moves its session to a
// process of its own (Claude Code's background mode ends the process agx
// started and hosts the conversation in a new one) keeps its run alive:
// a later process of the same agent binary with the run's AGX_RUN_ID in
// its start env is the run's process now. agx live list shows it with
// that pid, agx live use can still switch it, agx clean keeps it. A
// shell that kept the variable, or a process older than the run, does
// not count; the environments are read once for every ended run.
func TestLiveRunFollowedToNewProcess(t *testing.T) {
	start := livenessNow.Add(-2 * time.Hour)
	const (
		moved = "20261121-120000-move" // the session moved to pid 400
		shell = "20261121-120001-shel" // only a shell keeps its id
		older = "20261121-120002-oldr" // a process older than the run
	)
	procs := &agenttest.FakeProcesses{
		List: []agentio.Process{
			{PID: 400, Start: start.Add(time.Hour), CommandLine: "/opt/acme/bin/claude.exe --session-id 0f0f"},
			{PID: 401, Start: start.Add(time.Hour), CommandLine: "/bin/zsh -i"},
			{PID: 402, Start: start.Add(-time.Hour), CommandLine: "claude"},
		},
		Envs: map[int][]string{
			400: {"HOME=/home/alice", run.EnvRunID + "=" + moved},
			401: {run.EnvRunID + "=" + shell},
			402: {run.EnvRunID + "=" + older},
		},
	}
	a := livenessApp(t, procs)
	writeRun(t, a, moved, 100, start, "alice", livenessNow.Add(-time.Minute))
	writeRun(t, a, shell, 101, start, "bob", livenessNow.Add(-time.Minute))
	writeRun(t, a, older, 102, start, "bob", livenessNow.Add(-time.Minute))
	ctx := context.Background()

	runs, err := a.LiveList(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].ID != moved || runs[0].PID != 400 || runs[0].Liveness != "alive" ||
		runs[0].Reason != "running as pid 400; the agent moved there from pid 100" {
		t.Fatalf("live runs %+v", runs)
	}
	if procs.EnvBatchCalls != 1 {
		t.Errorf("%d environment reads, want 1 for every ended run", procs.EnvBatchCalls)
	}
	if _, err := a.LiveUse(ctx, LiveUseOptions{ID: moved, Login: "auto"}); err != nil {
		t.Errorf("live use on the moved run: %v", err)
	}
	if _, err := a.LiveUse(ctx, LiveUseOptions{ID: shell, Login: "auto"}); err == nil {
		t.Error("live use on an ended run was accepted")
	}
	res, err := a.Clean(ctx, CleanOptions{})
	if err != nil {
		t.Fatal(err)
	}
	actions := map[string]CleanAction{}
	for _, r := range res.Runs {
		actions[r.ID] = r.Action
	}
	if actions[moved] != CleanKeep || actions[shell] != CleanDelete || actions[older] != CleanDelete {
		t.Errorf("clean %v", actions)
	}
}
