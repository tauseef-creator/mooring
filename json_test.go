package main

import (
	"bytes"
	"encoding/json"
	"net/netip"
	"reflect"
	"testing"
	"time"

	"github.com/tauseef-creator/mooring/internal/containers"
	"github.com/tauseef-creator/mooring/internal/ports"
)

func TestPrintJSON(t *testing.T) {
	local := []netip.Addr{netip.MustParseAddr("127.0.0.1")}
	snap := snapshot{
		listeners: []ports.Listener{
			{Port: 53, Addrs: local, UID: 987654},
			{Port: 3000, Addrs: local, UID: 987654, PID: 42, Command: "sh -c 'a && b'", Cwd: "/nowhere/shop",
				Started: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
				Agent:   &ports.Agent{Name: "claude", Session: "s1", PID: 9, State: ports.AgentEnded}},
			{Port: 5432, Addrs: local, UID: 987654},
		},
		containers: map[uint16]containers.Container{
			5432: {ID: "abc", Name: "db", Image: "postgres", Endpoint: containers.Endpoint{Runtime: "docker"}},
		},
	}
	rows, _ := buildRows(snap, testNow)
	var b bytes.Buffer
	if err := printJSON(&b, rows); err != nil {
		t.Fatal(err)
	}
	var got []map[string]any
	if err := json.Unmarshal(b.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	addrs := []any{"127.0.0.1"}
	want := []map[string]any{
		{"port": 53.0, "addresses": addrs, "user": "987654"},
		{"port": 3000.0, "addresses": addrs, "user": "987654", "pid": 42.0, "command": "sh -c 'a && b'",
			"directory": "/nowhere/shop", "project": "/nowhere/shop", "started": "2026-01-02T03:04:05Z",
			"agent": map[string]any{"name": "claude", "state": "ended", "session": "s1", "pid": 9.0}},
		{"port": 5432.0, "addresses": addrs, "user": "987654", "command": "docker: db",
			"container": map[string]any{"runtime": "docker", "name": "db", "id": "abc", "image": "postgres"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func TestPrintJSONEmpty(t *testing.T) {
	var b bytes.Buffer
	if err := printJSON(&b, nil); err != nil {
		t.Fatal(err)
	}
	if b.String() != "[]\n" {
		t.Errorf("got %q, want an empty array", b.String())
	}
}
