package ports

import (
	"errors"
	"io/fs"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// AgentState says whether the agent session that started a process is still
// running.
type AgentState string

const (
	AgentRunning AgentState = "running"
	AgentEnded   AgentState = "ended"
	AgentUnknown AgentState = "unknown" // the evidence is missing or ambiguous
)

// Agent is the AI coding agent session a process was started from.
type Agent struct {
	Name    string // such as "claude"
	Session string // the agent's own session ID, empty if it does not set one
	PID     int    // the agent's process, 0 if it does not set one
	State   AgentState
}

// agentMarkers describes the environment variables agents set on the commands
// they run. Children inherit them, so they still identify the agent after a
// server is detached and its parent process is gone.
var agentMarkers = []struct {
	name    string
	present string // set, to any value, on every command the agent runs
	session string // holds the session ID, if the agent sets one
	pid     string // holds the agent's PID, if the agent sets one
}{
	{"claude", "CLAUDECODE", "CLAUDE_CODE_SESSION_ID", "CLAUDE_PID"},
	{"codex", "CODEX_THREAD_ID", "CODEX_THREAD_ID", ""},
	{"gemini", "GEMINI_CLI", "", ""},
	{"cursor", "CURSOR_AGENT", "", ""},
	{"opencode", "OPENCODE", "", ""},
}

// genericMarker is a cross-tool convention holding the agent's name.
const genericMarker = "AI_AGENT"

// genericName limits what is accepted from genericMarker, which can hold
// anything.
var genericName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,31}$`)

// agentFor returns the agent session pid was started from, or nil if there is
// no sign of one. started is when pid started.
func agentFor(procfs fs.FS, clk clock, pid int, started time.Time) *Agent {
	env := environ(procfs, pid)
	var a *Agent
	for _, m := range agentMarkers {
		if env[m.present] == "" {
			continue
		}
		if a != nil {
			// One agent ran inside another, and the environment does not say
			// which is the inner one. A live outer session still counts.
			if a.State == AgentEnded {
				a.State = AgentUnknown
			}
			continue
		}
		a = &Agent{Name: m.name, Session: env[m.session], State: AgentUnknown}
		if n, err := strconv.Atoi(env[m.pid]); err == nil && n > 0 {
			a.PID = n
			a.State = agentState(procfs, clk, pid, started, n)
		}
	}
	if a == nil && genericName.MatchString(env[genericMarker]) {
		a = &Agent{Name: env[genericMarker], State: AgentUnknown}
	}
	return a
}

// agentState reports whether agentPID is still the agent that started pid. It
// says AgentEnded only with proof, since callers stop processes based on it.
func agentState(procfs fs.FS, clk clock, pid int, started time.Time, agentPID int) AgentState {
	// agentPID means something else in another PID namespace, such as a
	// container or a sandbox.
	own, err := fs.ReadLink(procfs, "self/ns/pid")
	if err != nil {
		return AgentUnknown
	}
	theirs, err := fs.ReadLink(procfs, path.Join(strconv.Itoa(pid), "ns/pid"))
	if err != nil || own != theirs {
		return AgentUnknown
	}

	if _, err := fs.Stat(procfs, strconv.Itoa(agentPID)); errors.Is(err, fs.ErrNotExist) {
		return AgentEnded
	}
	agentStarted := clk.started(procfs, agentPID)
	if agentStarted.IsZero() || started.IsZero() {
		return AgentUnknown
	}
	// An agent starts before its children, so a younger process is an
	// unrelated one that reused the PID.
	if agentStarted.After(started) {
		return AgentEnded
	}
	return AgentRunning
}

// environ returns the environment pid was started with. It is empty for
// processes that cannot be inspected.
func environ(procfs fs.FS, pid int) map[string]string {
	b, err := fs.ReadFile(procfs, path.Join(strconv.Itoa(pid), "environ"))
	if err != nil {
		return nil
	}
	env := make(map[string]string)
	for entry := range strings.SplitSeq(string(b), "\x00") {
		if name, value, ok := strings.Cut(entry, "="); ok {
			env[name] = value
		}
	}
	return env
}
