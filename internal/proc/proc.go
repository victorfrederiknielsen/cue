// Package proc reads the process table.
package proc

import "syscall"

// Info is one process.
type Info struct {
	PID  int
	PPID int
	PGID int
	// Start is an identity value: together with PID it identifies one process. It is not
	// a time, and its unit differs by platform: microseconds since the epoch on darwin,
	// clock ticks since boot on Linux.
	Start int64
	Comm  string
}

// StartTime returns a process's start value, or 0 when it does not exist.
func StartTime(pid int) int64 {
	i, err := Get(pid)
	if err != nil {
		return 0
	}
	return i.Start
}

// Alive reports whether pid is the same process that started at start.
func Alive(pid int, start int64) bool {
	if pid <= 0 {
		return false
	}
	i, err := Get(pid)
	return err == nil && i.Start == start
}

// Descendants returns every process below root, and every process in group pgid.
func Descendants(root, pgid int) []Info {
	all, err := All()
	if err != nil {
		return nil
	}
	kids := map[int][]Info{}
	for _, p := range all {
		kids[p.PPID] = append(kids[p.PPID], p)
	}
	seen := map[int]bool{}
	var out []Info
	var walk func(int)
	walk = func(pid int) {
		for _, c := range kids[pid] {
			if !seen[c.PID] {
				seen[c.PID] = true
				out = append(out, c)
				walk(c.PID)
			}
		}
	}
	walk(root)
	if pgid > 0 {
		for _, p := range all {
			if p.PGID == pgid && !seen[p.PID] && p.PID != root {
				seen[p.PID] = true
				out = append(out, p)
			}
		}
	}
	return out
}

// EnvValue returns the value of one variable in a process's environment.
func EnvValue(pid int, name string) string {
	env, err := Env(pid)
	if err != nil {
		return ""
	}
	pre := name + "="
	for _, e := range env {
		if len(e) > len(pre) && e[:len(pre)] == pre {
			return e[len(pre):]
		}
	}
	return ""
}

// Kill sends sig to pid when it is still the process that started at start.
func Kill(pid int, start int64, sig syscall.Signal) bool {
	if !Alive(pid, start) {
		return false
	}
	return syscall.Kill(pid, sig) == nil
}
