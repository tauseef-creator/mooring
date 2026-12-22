package main

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"reflect"
	"testing"
	"time"

	"github.com/tauseef-creator/mooring/internal/containers"
	"github.com/tauseef-creator/mooring/internal/ports"
)

func TestOrphanTargets(t *testing.T) {
	agent := func(s ports.AgentState) *ports.Agent { return &ports.Agent{Name: "claude", PID: 9, State: s} }
	snap := snapshot{
		listeners: []ports.Listener{
			{Port: 3000, PID: 1, Command: "vite", Agent: agent(ports.AgentEnded)},
			{Port: 3000, PID: 2, Command: "vite", Agent: agent(ports.AgentRunning)}, // same port, live session
			{Port: 3001, PID: 1, Command: "vite", Agent: agent(ports.AgentEnded)},   // second port of PID 1
			{Port: 3002, PID: 3, Command: "vite", Agent: agent(ports.AgentUnknown)},
			{Port: 3003, PID: 4, Command: "vite"},
			{Port: 3004},
			{Port: 3005, PID: 5, Command: "docker-proxy", Agent: agent(ports.AgentEnded)},
			{Port: 3006, PID: 6, Command: "proxy", Agent: agent(ports.AgentEnded)},
			{Port: 3007, PID: 7, Command: "node api.js", Agent: agent(ports.AgentEnded)},
		},
		containers: map[uint16]containers.Container{3006: {Name: "db"}},
	}
	want := []target{
		{port: 3000, what: `"vite" (PID 1)`, pids: []int{1}},
		{port: 3007, what: `"node api.js" (PID 7)`, pids: []int{7}},
	}
	if got := orphanTargets(snap); !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestCleanUsageErrors(t *testing.T) {
	for _, args := range [][]string{{"-nope"}, {"3000"}, {"-timeout", "0s"}} {
		if code := runClean(args); code != 2 {
			t.Errorf("runClean(%q) = %d, want 2", args, code)
		}
	}
}

// TestServerHelper is not a test: startServer runs it as a child process that
// listens on a port until it is stopped.
func TestServerHelper(t *testing.T) {
	if os.Getenv("MOORING_TEST_SERVER") == "" {
		t.Skip("helper process")
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	fmt.Println("ready")
	time.Sleep(time.Minute)
}

// startServer starts a listening process that claims to come from agentPID.
func startServer(t *testing.T, agentPID int) (pid int, exited func() bool) {
	t.Helper()
	cmd := exec.Command(os.Args[0], "-test.run=^TestServerHelper$")
	cmd.Env = []string{"MOORING_TEST_SERVER=1", "CLAUDECODE=1", fmt.Sprintf("CLAUDE_PID=%d", agentPID)}
	return startChild(t, cmd)
}

// TestCleanTargetsRealProcesses runs the whole path against the real /proc,
// but stops only the servers it started itself: the machine running the tests
// may have orphans of its own.
func TestCleanTargetsRealProcesses(t *testing.T) {
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	orphan, orphanExited := startServer(t, gone.Process.Pid)
	live, liveExited := startServer(t, os.Getpid())

	ls, err := ports.List(os.DirFS("/proc"))
	if err != nil {
		t.Fatal(err)
	}
	var found *target
	for _, tg := range orphanTargets(snapshot{listeners: ls}) {
		switch tg.pids[0] {
		case orphan:
			found = &tg
		case live:
			t.Fatal("a server whose agent is running would be stopped")
		}
	}
	if found == nil {
		t.Fatal("the orphaned server was not found")
	}
	if _, err := found.stop(5 * time.Second); err != nil {
		t.Fatal(err)
	}
	if !waitUntil(orphanExited, 5*time.Second) {
		t.Error("the orphaned server is still running")
	}
	if liveExited() {
		t.Error("the live session's server was stopped")
	}
}
