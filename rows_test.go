package main

import (
	"slices"
	"testing"

	"github.com/tauseef-creator/mooring/internal/containers"
	"github.com/tauseef-creator/mooring/internal/ports"
)

func TestAgentColumn(t *testing.T) {
	ended := &ports.Agent{Name: "claude", PID: 9, State: ports.AgentEnded}
	snap := snapshot{
		listeners: []ports.Listener{
			{Port: 3000, PID: 1, Command: "vite", Agent: ended},
			{Port: 3001, PID: 2, Command: "vite", Agent: &ports.Agent{Name: "claude", State: ports.AgentRunning}},
			{Port: 3002, PID: 3, Command: "vite", Agent: &ports.Agent{Name: "codex", State: ports.AgentUnknown}},
			{Port: 3003, PID: 4, Command: "vite"},
			{Port: 3004, PID: 5, Command: "something", Agent: ended},               // published by a container
			{Port: 3005, PID: 6, Command: "rootlessport", Agent: ended},            // its engine API is unavailable
			{Port: 3006, PID: 7, Command: "/usr/bin/pasta --config", Agent: ended}, // same
		},
		containers: map[uint16]containers.Container{3004: {Name: "db"}},
	}
	want := []string{"claude (ended)", "claude", "codex", "-", "-", "-", "-"}
	rows, _ := buildRows(snap, testNow)
	for i, r := range rows {
		if got := r.cells()[agentColumn]; got != want[i] {
			t.Errorf("port %d: AGENT = %q, want %q", r.Port, got, want[i])
		}
	}
	// Unknown and running sessions, and containers, are not orphans.
	if got := portsOf(orphanedRows(rows)); !slices.Equal(got, []uint16{3000}) {
		t.Errorf("orphaned ports = %v, want [3000]", got)
	}
}
