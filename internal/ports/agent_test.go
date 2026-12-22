package ports

import (
	"errors"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

// statAt is a <pid>/stat line with the given starttime in ticks.
func statAt(ticks int) *fstest.MapFile {
	return &fstest.MapFile{Data: fmt.Appendf(nil, "1 (x) S 1 1 1 0 -1 0 0 0 0 0 0 0 0 0 20 0 1 0 %d 0 0", ticks)}
}

const (
	serverPID = 200
	agentPID  = 100
)

// agentProc is a procfs where serverPID started at tick 500 with env.
func agentProc(env ...string) fstest.MapFS {
	return fstest.MapFS{
		"self/ns/pid": link("pid:[1]"),
		"200/ns/pid":  link("pid:[1]"),
		"200/stat":    statAt(500),
		"200/environ": {Data: []byte(strings.Join(env, "\x00") + "\x00")},
	}
}

func detect(procfs fs.FS) *Agent {
	clk := clock{boot: time.Unix(1700000000, 0), hz: 100}
	return agentFor(procfs, clk, serverPID, clk.started(procfs, serverPID))
}

func TestAgentName(t *testing.T) {
	tests := []struct {
		name string
		env  []string
		want *Agent
	}{
		{"none", []string{"HOME=/home/me", "PATH=/bin"}, nil},
		{"empty marker", []string{"CLAUDECODE="}, nil},
		{"value containing a marker", []string{"NOTE=CLAUDECODE=1"}, nil},
		{"claude without a PID", []string{"CLAUDECODE=1", "CLAUDE_CODE_SESSION_ID=s1"}, &Agent{Name: "claude", Session: "s1", State: AgentUnknown}},
		{"claude with a bad PID", []string{"CLAUDECODE=1", "CLAUDE_PID=-4"}, &Agent{Name: "claude", State: AgentUnknown}},
		{"codex", []string{"CODEX_THREAD_ID=t1"}, &Agent{Name: "codex", Session: "t1", State: AgentUnknown}},
		{"gemini", []string{"GEMINI_CLI=1"}, &Agent{Name: "gemini", State: AgentUnknown}},
		{"cursor", []string{"CURSOR_AGENT=1"}, &Agent{Name: "cursor", State: AgentUnknown}},
		{"opencode", []string{"OPENCODE=1"}, &Agent{Name: "opencode", State: AgentUnknown}},
		{"generic", []string{"AI_AGENT=my-agent"}, &Agent{Name: "my-agent", State: AgentUnknown}},
		{"known name wins over generic", []string{"AI_AGENT=claude-code_2_agent", "CLAUDECODE=1"}, &Agent{Name: "claude", State: AgentUnknown}},
		{"generic with control characters", []string{"AI_AGENT=\x1b[31mred"}, nil},
	}
	for _, tt := range tests {
		if got := detect(agentProc(tt.env...)); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: got %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestAgentState(t *testing.T) {
	tests := []struct {
		name  string
		env   []string
		setup func(fstest.MapFS)
		want  AgentState
	}{
		{"agent alive", nil, func(p fstest.MapFS) { p["100/stat"] = statAt(400) }, AgentRunning},
		{"started in the same tick", nil, func(p fstest.MapFS) { p["100/stat"] = statAt(500) }, AgentRunning},
		{"agent gone", nil, func(fstest.MapFS) {}, AgentEnded},
		{"agent PID reused", nil, func(p fstest.MapFS) { p["100/stat"] = statAt(900) }, AgentEnded},
		{"agent start time unreadable", nil, func(p fstest.MapFS) { p["100/comm"] = &fstest.MapFile{} }, AgentUnknown},
		{"other PID namespace", nil, func(p fstest.MapFS) { p["200/ns/pid"] = link("pid:[2]") }, AgentUnknown},
		{"namespace unreadable", nil, func(p fstest.MapFS) { delete(p, "200/ns/pid") }, AgentUnknown},
		{"own namespace unreadable", nil, func(p fstest.MapFS) { delete(p, "self/ns/pid") }, AgentUnknown},
		{"ended, but another agent is involved", []string{"CODEX_THREAD_ID=t1"}, func(fstest.MapFS) {}, AgentUnknown},
		{"alive, and another agent is involved", []string{"CODEX_THREAD_ID=t1"}, func(p fstest.MapFS) { p["100/stat"] = statAt(400) }, AgentRunning},
	}
	for _, tt := range tests {
		procfs := agentProc(append(tt.env, "CLAUDECODE=1", fmt.Sprintf("CLAUDE_PID=%d", agentPID))...)
		tt.setup(procfs)
		a := detect(procfs)
		if a == nil {
			t.Errorf("%s: no agent", tt.name)
			continue
		}
		if a.State != tt.want || a.PID != agentPID {
			t.Errorf("%s: state %q, PID %d; want %q, %d", tt.name, a.State, a.PID, tt.want, agentPID)
		}
	}
}

// deniedFS refuses to stat one entry without saying it is missing.
type deniedFS struct {
	fstest.MapFS
	name string
}

func (d deniedFS) Stat(name string) (fs.FileInfo, error) {
	if name == d.name {
		return nil, &fs.PathError{Op: "stat", Path: name, Err: fs.ErrPermission}
	}
	return d.MapFS.Stat(name)
}

func TestAgentStateNeedsProofOfExit(t *testing.T) {
	procfs := deniedFS{agentProc("CLAUDECODE=1", "CLAUDE_PID=100"), "100"}
	if _, err := fs.Stat(procfs, "100"); !errors.Is(err, fs.ErrPermission) {
		t.Fatalf("stat error = %v, want permission denied", err)
	}
	if a := detect(procfs); a.State != AgentUnknown {
		t.Errorf("state = %q, want %q when the agent cannot be inspected", a.State, AgentUnknown)
	}
}

func TestListReportsAgent(t *testing.T) {
	procfs := fakeProc()
	procfs["1234/environ"] = &fstest.MapFile{Data: []byte("CLAUDECODE=1\x00CLAUDE_CODE_SESSION_ID=s1\x00")}
	ls, err := List(procfs)
	if err != nil {
		t.Fatal(err)
	}
	if a := ls[0].Agent; a == nil || a.Name != "claude" || a.Session != "s1" {
		t.Errorf("agent for port %d = %+v, want claude session s1", ls[0].Port, a)
	}
	if a := ls[1].Agent; a != nil {
		t.Errorf("agent for a hidden process = %+v, want nil", a)
	}
}
