package main

import (
	"encoding/json"
	"io"
	"net/netip"
	"strconv"
	"time"
)

// portJSON is one port in the output of "mooring list -json". Scripts rely on
// it, so only add fields. Unknown values are left out.
type portJSON struct {
	Port      uint16         `json:"port"`
	Addresses []netip.Addr   `json:"addresses"`
	User      string         `json:"user"`
	PID       int            `json:"pid,omitempty"`
	Command   string         `json:"command,omitempty"`
	Directory string         `json:"directory,omitempty"`
	Project   string         `json:"project,omitempty"`
	Branch    string         `json:"branch,omitempty"`
	Started   time.Time      `json:"started,omitzero"`
	Agent     *agentJSON     `json:"agent,omitempty"`
	Container *containerJSON `json:"container,omitempty"`
}

type agentJSON struct {
	Name    string `json:"name"`
	State   string `json:"state"` // "running", "ended" or "unknown"
	Session string `json:"session,omitempty"`
	PID     int    `json:"pid,omitempty"`
}

type containerJSON struct {
	Runtime string `json:"runtime"`
	Name    string `json:"name"`
	ID      string `json:"id"`
	Image   string `json:"image,omitempty"`
}

// printJSON writes rows as a JSON array, which is empty rather than null when
// there are none.
func printJSON(w io.Writer, rows []row) error {
	known := func(cell string) string {
		if cell == "-" {
			return ""
		}
		return cell
	}
	out := make([]portJSON, 0, len(rows))
	for _, r := range rows {
		p := portJSON{
			Port: r.Port, Addresses: r.Addrs, User: r.User,
			Command: known(r.Command), Directory: r.Dir, Project: known(r.Project), Branch: r.Branch,
			Started: r.Started,
		}
		p.PID, _ = strconv.Atoi(r.PID) // 0 for "-"
		if a := r.Session; a != nil {
			p.Agent = &agentJSON{Name: a.Name, State: string(a.State), Session: a.Session, PID: a.PID}
		}
		if c := r.Container; c != nil {
			p.Container = &containerJSON{Runtime: c.Endpoint.Runtime, Name: c.Name, ID: c.ID, Image: c.Image}
		}
		out = append(out, p)
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	return enc.Encode(out)
}
