package main

import (
	"errors"
	"flag"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/tauseef-creator/mooring/internal/ports"
)

const cleanUsage = `Usage: mooring clean [flags]

Stops the servers left behind by AI agent sessions that have ended. Servers
whose session is running or unknown are never touched, nor are containers.

Flags:
`

func runClean(args []string) int {
	flags := flag.NewFlagSet("clean", flag.ContinueOnError)
	var yes bool
	flags.BoolVar(&yes, "y", false, "do not ask for confirmation")
	flags.BoolVar(&yes, "yes", false, "same as -y")
	timeout := flags.Duration("timeout", defaultKillTimeout, "how long to wait after SIGTERM before sending SIGKILL")
	flags.Usage = func() {
		fmt.Fprint(flags.Output(), cleanUsage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 0 {
		errorf("unexpected argument %q", flags.Arg(0))
		return 2
	}
	if *timeout <= 0 {
		errorf("invalid -timeout %v: want a positive duration", *timeout)
		return 2
	}

	snap, err := scan()
	if err != nil {
		errorf("%v", err)
		return 1
	}
	if snap.warning != nil {
		errorf("warning: %v", snap.warning)
	}
	targets := orphanTargets(snap)
	if len(targets) == 0 {
		fmt.Println("No servers left behind by ended agent sessions.")
		return 0
	}
	for _, t := range targets {
		fmt.Printf("port %d: %s\n", t.port, t.what)
	}
	if !confirm(fmt.Sprintf("Stop %s?", plural(len(targets), "server")), yes) {
		return 1
	}

	msgs, errs := stopAll(targets, *timeout)
	code := 0
	for i := range targets {
		if errs[i] != nil {
			errorf("%v", errs[i])
			code = 1
			continue
		}
		fmt.Println(msgs[i])
	}
	return code
}

// stopAll stops the targets together, so one that ignores SIGTERM does not
// delay the rest. The results are in the order of targets.
func stopAll(targets []target, timeout time.Duration) (msgs []string, errs []error) {
	msgs = make([]string, len(targets))
	errs = make([]error, len(targets))
	var wg sync.WaitGroup
	for i, t := range targets {
		wg.Go(func() { msgs[i], errs[i] = t.stop(timeout) })
	}
	wg.Wait()
	return msgs, errs
}

// orphanTargets returns the processes left behind by ended agent sessions,
// one target each. Unlike findTarget it never includes other processes that
// share a port, since those may belong to a live session.
func orphanTargets(snap snapshot) []target {
	var targets []target
	for _, l := range snap.listeners {
		a := agentOf(snap, l)
		if a == nil || a.State != ports.AgentEnded {
			continue
		}
		listed := slices.ContainsFunc(targets, func(t target) bool { return t.pids[0] == l.PID })
		if listed {
			continue // it listens on several ports
		}
		targets = append(targets, target{port: l.Port, what: describeProcess(l), pids: []int{l.PID}})
	}
	return targets
}
