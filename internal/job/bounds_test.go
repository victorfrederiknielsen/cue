package job

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A cron that never fires, or fires more often than every 30s, is refused. Descriptors and a
// CRON_TZ prefix load, as the schema says.
func TestCheckCron(t *testing.T) {
	cases := []struct {
		expr, want string
	}{
		{"0 7 * * 1-5", ""},
		{"0 0 29 2 *", ""},
		{"@daily", ""},
		{"@hourly", ""},
		{"@every 30s", ""},
		{"@every 5m", ""},
		{"CRON_TZ=Europe/Amsterdam 0 7 * * *", ""},
		{"0 0 30 2 *", "never fires"},
		{"0 0 31 4 *", "never fires"},
		{"@every 1s", "at least 30s"},
		{"@every 29s", "at least 30s"},
		{"CRON_TZ=UTC @every 5s", "at least 30s"},
		{"61 * * * *", "end of range"},
		{"CRON_TZ=Nowhere/City 0 7 * * *", "provided bad location"},
	}
	for _, c := range cases {
		err := CheckCron(c.expr)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("CheckCron(%q) = %v, want nil", c.expr, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("CheckCron(%q) = %v, want %q", c.expr, err, c.want)
		}
	}
}

// A job whose cron never fires has no next trigger: the zero time, never a time in the past.
func TestNextTriggerNeverFires(t *testing.T) {
	j := &Job{Trigger: Trigger{Cron: "0 0 30 2 *"}}
	if got := j.NextTrigger(time.Now()); !got.IsZero() {
		t.Errorf("NextTrigger = %v, want the zero time", got)
	}
}

// ParseDuration takes whole days and Go durations only.
func TestParseDurationStrict(t *testing.T) {
	good := map[string]time.Duration{"7d": 7 * 24 * time.Hour, "0d": 0, " 2d ": 48 * time.Hour, "36h": 36 * time.Hour, "5m": 5 * time.Minute}
	for in, want := range good {
		if got, err := ParseDuration(in); err != nil || got != want {
			t.Errorf("ParseDuration(%q) = %v, %v; want %v", in, got, err, want)
		}
	}
	for _, in := range []string{"5dd", "1.5d", "-5d", "d", "5 d", "x5d", "5d5", "999999d", "5", ""} {
		if got, err := ParseDuration(in); err == nil {
			t.Errorf("ParseDuration(%q) = %v, want an error", in, got)
		}
	}
}

// Validate refuses negative counts and durations, costs that are not finite numbers of 0 or
// more, a bad duration, and an empty program name.
func TestValidateBounds(t *testing.T) {
	base := "version: 1\nskill: x\ntrigger: {every: 3m}\npolicy: {commands: [ls]}\n"
	cases := []struct {
		name, extra, want string
	}{
		{"max_attempts", "limit: {max_attempts: -1}\n", "limit.max_attempts must be at least 1"},
		{"max_requeues", "limit: {max_requeues: -2}\n", "limit.max_requeues must be at least 1"},
		{"max_items", "limit: {max_items: -3}\n", "limit.max_items must be at least 1"},
		{"max_cost nan", "limit: {max_cost: .nan}\n", "limit.max_cost must be a number of dollars"},
		{"max_cost negative", "limit: {max_cost: -1}\n", "limit.max_cost must be a number of dollars"},
		{"daily_cost inf", "limit: {daily_cost: .inf}\n", "limit.daily_cost must be a number of dollars"},
		{"daily_cost -inf", "limit: {daily_cost: -.inf}\n", "limit.daily_cost must be a number of dollars"},
		{"timeout", "limit: {timeout: -5m}\n", "limit.timeout must be more than 0"},
		{"waiting_ttl", "limit: {waiting_ttl: -1h}\n", "limit.waiting_ttl must be more than 0"},
		{"gate timeout", "gate: {command: [./g], timeout: -1m}\n", "gate.timeout must be more than 0"},
		{"gate hook_timeout", "gate: {command: [./g], protocol: 2, hook_timeout: -1m}\n", "gate.hook_timeout must be more than 0"},
		{"gate empty command", "gate: {command: [\"\"]}\n", "gate.command[0] must name a program"},
		{"ok costs", "limit: {max_cost: 0.5, daily_cost: 5}\n", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := LoadBytesIn("x.yaml", []byte(base+c.extra), nil)
			switch {
			case c.want == "" && err != nil:
				t.Fatalf("error %v, want none", err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
	other := []struct {
		name, body, want string
	}{
		{"every 5dd", "version: 1\nskill: x\ntrigger: {every: 5dd}\n", "give whole days"},
		{"every negative", "version: 1\nskill: x\ntrigger: {every: -5m}\n", "trigger.every must be at least 30s"},
		{"cron never", "version: 1\nskill: x\ntrigger: {cron: \"0 0 30 2 *\"}\n", "never fires"},
		{"cron every 1s", "version: 1\nskill: x\ntrigger: {cron: \"@every 1s\"}\n", "at least 30s"},
		{"empty command", "version: 1\nharness: exec\ncommand: [\"\"]\ntrigger: {every: 3m}\n", "command[0] must name a program"},
		{"blank command", "version: 1\nharness: exec\ncommand: [\"  \", x]\ntrigger: {every: 3m}\n", "command[0] must name a program"},
	}
	for _, c := range other {
		t.Run(c.name, func(t *testing.T) {
			_, err := LoadBytesIn("x.yaml", []byte(c.body), nil)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error %v, want %q", err, c.want)
			}
		})
	}
}

// A lifecycle refuses shared costs that are not finite numbers of 0 or more.
func TestLifecycleLimitFiniteCost(t *testing.T) {
	for _, v := range []float64{-1, math.NaN(), math.Inf(1)} {
		lim := LifecycleLimit{MaxCost: v, DailyCost: v}
		p := strings.Join(lim.validate(), "; ")
		if !strings.Contains(p, "limit.max_cost") || !strings.Contains(p, "limit.daily_cost") {
			t.Errorf("costs %v: problems %q", v, p)
		}
	}
}

// StartProblems names a missing cwd and an absolute exec command that cannot run.
func TestStartProblems(t *testing.T) {
	dir := t.TempDir()
	prog := filepath.Join(dir, "run.sh")
	if err := os.WriteFile(prog, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	plain := filepath.Join(dir, "plain.txt")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		j    Job
		want []string
	}{
		{"ok", Job{Harness: "exec", Cwd: dir, Command: []string{prog}}, nil},
		{"relative command", Job{Harness: "exec", Cwd: dir, Command: []string{"sh", "-c", "true"}}, nil},
		{"no cwd", Job{Harness: "exec", Command: []string{prog}}, nil},
		{"missing cwd", Job{Harness: "exec", Cwd: filepath.Join(dir, "gone"), Command: []string{prog}}, []string{"does not exist"}},
		{"cwd is a file", Job{Harness: "claude-code", Cwd: plain}, []string{"is not a folder"}},
		{"missing command", Job{Harness: "exec", Cwd: dir, Command: []string{"/nonexistent/bin"}}, []string{"command /nonexistent/bin does not exist"}},
		{"not executable", Job{Harness: "exec", Command: []string{plain}}, []string{"is not a program that can run"}},
		{"folder as command", Job{Harness: "exec", Command: []string{dir}}, []string{"is not a program that can run"}},
		{"claude-code ignores command", Job{Harness: "claude-code", Command: []string{"/nonexistent/bin"}}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := c.j.StartProblems()
			if len(got) != len(c.want) {
				t.Fatalf("StartProblems = %q, want %d problems like %q", got, len(c.want), c.want)
			}
			for i, w := range c.want {
				if !strings.Contains(got[i], w) {
					t.Errorf("problem %q lacks %q", got[i], w)
				}
			}
		})
	}
}
