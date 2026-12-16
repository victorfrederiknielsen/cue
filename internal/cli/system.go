package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/proc"
	"github.com/victorfrederiknielsen/cue/internal/settings"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// installedBin is where cue daemon install copies the binary. launchd agents cannot
// read ~/Documents, so the daemon must not run from there.
func installedBin() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".local", "share", "cue", "bin", "cue")
}

func cmdDaemon(args []string) int {
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "", "run":
		self, _ := os.Executable()
		self, _ = filepath.EvalSymlinks(self)
		d, err := daemon.New(self)
		if err != nil {
			return fail(err)
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
		defer stop()
		fmt.Fprintf(os.Stderr, "cue daemon running (pid %d); log: %s\n", os.Getpid(), daemon.LogTarget())
		if err := d.Run(ctx); err != nil {
			return fail(err)
		}
		return 0
	case "install":
		return daemonInstall()
	case "uninstall":
		if err := serviceUninstall(); err != nil {
			return fail(err)
		}
		fmt.Println(uninstallText())
		return 0
	case "status":
		return daemonStatus()
	}
	return fail(fmt.Errorf("usage: cue daemon [run|install|uninstall|status]"))
}

// errNoLinger is what serviceInstall returns, after it did every step, when lingering is
// off. Only the Linux service returns it.
var errNoLinger = errors.New("lingering is off")

func daemonInstall() int {
	if err := serviceSupported(); err != nil {
		return fail(err)
	}
	self, _ := os.Executable()
	self, _ = filepath.EvalSymlinks(self)
	bin := installedBin()
	if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
		return fail(err)
	}
	if self != bin {
		if err := copyFile(self, bin); err != nil {
			return fail(err)
		}
	}
	// A failed signature is not fatal; the note says what it means.
	if note, _ := signBinary(bin); note != "" {
		fmt.Println(note)
	}
	paths.EnsureDirs()
	// errNoLinger is not a failed step: install did every step, and the exit code tells a
	// provisioning script that lingering is still off.
	noLinger := false
	if err := serviceInstall(bin, serviceEnv()); errors.Is(err, errNoLinger) {
		noLinger = true
	} else if err != nil {
		return fail(err)
	}
	// A first start on a slow machine can take longer than 5 seconds, so wait up to 20.
	for i := 0; i < 80; i++ {
		if c, err := client.New(); err == nil && c.Get("/status", nil) == nil {
			fmt.Println("The daemon answers.")
			if noLinger {
				return 1
			}
			return 0
		}
		time.Sleep(250 * time.Millisecond)
	}
	fmt.Println("The daemon does not answer yet. See " + serviceLogHint())
	return 1
}

// serviceEnv returns the environment of the installed service: PATH (from config.yaml
// when it sets one) and HOME always, CUE_HOME and CUE_CONFIG when they are set.
func serviceEnv() map[string]string {
	path := os.Getenv("PATH")
	if cfg := config.Load(); cfg.Path != "" {
		path = cfg.Path
	}
	env := map[string]string{"PATH": path, "HOME": os.Getenv("HOME")}
	for _, k := range []string{"CUE_HOME", "CUE_CONFIG"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
		}
	}
	return env
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	outf, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(outf, in); err != nil {
		outf.Close()
		return err
	}
	outf.Close()
	return os.Rename(tmp, dst)
}

func daemonStatus() int {
	c, err := client.New()
	var st map[string]any
	if err == nil {
		err = c.Get("/status", &st)
	}
	if err != nil {
		fmt.Println("daemon     not answering: " + err.Error())
	} else {
		fmt.Printf("daemon     pid %v · %v/%v running · %v queued · $%.2f today · %v in the inbox\n",
			st["pid"], st["running"], st["slots"], st["queued"], st["cost_today"], st["inbox"])
	}
	loaded, _, _, detail := serviceStateFn()
	fmt.Println(detail)
	if loaded {
		if _, text := serviceHome().text(); text != "" {
			fmt.Println("home       " + text)
		}
	}
	fmt.Printf("heartbeat  stale: %v\n", heartbeatStale())
	fmt.Printf("state      %s\n", paths.Root())
	if err != nil {
		return 1
	}
	return 0
}

// cmdWatchdog alerts when the daemon is down. It ignores a stale heartbeat right after
// boot or wake.
func cmdWatchdog(args []string) int {
	b, _ := os.ReadFile(paths.Heartbeat())
	var hb int64
	fmt.Sscan(strings.TrimSpace(string(b)), &hb)
	ref := max(hb, awakeSinceFn())
	staleFor := time.Since(time.Unix(ref, 0))
	stale := staleFor > 2*time.Minute
	loaded, running, failed, _ := serviceStateFn()
	var home svcHome
	if loaded {
		home = serviceHome()
		if home.pid > 0 && !home.ours {
			// The heartbeat and the service belong to two state folders.
			_, text := home.text()
			fmt.Println(text + " The watchdog checks only the state folder of the service, so it does nothing.")
			return 0
		}
	}
	if watchdogRestart(staleFor, loaded, running) {
		// The process runs but its main loop has stopped. SIGQUIT makes Go write every
		// goroutine's stack to stderr and exit; the service manager starts it again.
		if home.ours && quitFn(home.pid, home.start) {
			msg := "The cue daemon ran but wrote no heartbeat since " + time.Unix(hb, 0).Format("15:04") +
				". The watchdog restarted it. Its stacks are in " + stackLogHint()
			fmt.Println(daemon.AlertPrefix() + msg)
			if err := notifyFn("cue", msg); err != nil {
				fmt.Println("notification failed: " + err.Error())
			}
			return 1
		}
	}
	if watchdogAlert(stale, loaded, running, failed) {
		msg := "The cue daemon has not written a heartbeat since " + time.Unix(hb, 0).Format("15:04") + ". Run: cue doctor"
		if failed {
			msg = "The cue daemon service failed and systemd stopped restarting it. Run: cue doctor"
		}
		// The service manager keeps stdout in its log; the prefix sets the priority.
		fmt.Println(daemon.AlertPrefix() + msg)
		if err := notifyFn("cue", msg); err != nil {
			fmt.Println("notification failed: " + err.Error())
		}
		return 1
	}
	return 0
}

// The service lookups and actions of the watchdog, as variables so that a test can
// replace them.
var (
	serviceStateFn = serviceState
	servicePIDFn   = servicePID
	lockHolderFn   = daemon.LockHolder
	processHomeFn  = processHome
	quitFn         = func(pid int, start int64) bool { return proc.Kill(pid, start, syscall.SIGQUIT) }
	notifyFn       = daemon.Notify
	// awakeSinceFn returns the later of boot time and wake time, in Unix seconds.
	awakeSinceFn = func() int64 { return max(proc.BootTime(), proc.WakeTime()) }
)

// svcHome is the service daemon and the state folder that it serves.
type svcHome struct {
	pid   int    // the service daemon, or 0 when it does not run
	start int64  // its start value, when ours
	ours  bool   // the service daemon serves paths.Root()
	other string // the state folder that the service daemon uses, when not ours and known
}

// serviceHome finds out whether the service daemon serves the state folder paths.Root().
// It does when it holds the lock of that folder. When no live daemon holds the lock, it
// does when its CUE_HOME, or its HOME, names that folder: a daemon from before the lock
// writes no lock file.
func serviceHome() svcHome {
	h := svcHome{pid: servicePIDFn()}
	if h.pid <= 0 {
		return h
	}
	root := paths.Root()
	pid, start, alive := lockHolderFn(root)
	if alive && pid == h.pid {
		h.start, h.ours = start, true
		return h
	}
	h.other = processHomeFn(h.pid)
	if !alive && h.other != "" && sameDir(h.other, root) {
		if st := proc.StartTime(h.pid); st != 0 {
			h.start, h.ours, h.other = st, true, ""
		}
	}
	return h
}

// text returns a line that says which state folder the service daemon serves. ok is false
// when that is not paths.Root(). The text is empty when the service daemon does not run.
func (h svcHome) text() (ok bool, text string) {
	root := paths.Root()
	switch {
	case h.pid <= 0:
		return true, ""
	case h.ours:
		return true, fmt.Sprintf("The service daemon (pid %d) serves %s.", h.pid, root)
	case h.other != "" && !sameDir(h.other, root):
		return false, fmt.Sprintf("CUE_HOME is not the state folder of the service: the service daemon (pid %d) serves %s, not %s.", h.pid, h.other, root)
	}
	return false, fmt.Sprintf("CUE_HOME is not the state folder of the service: the service daemon (pid %d) does not hold the lock of %s.", h.pid, root)
}

// processHome returns the state folder of a cue process: its CUE_HOME, or the default
// folder under its HOME. It returns "" when it cannot read the environment.
func processHome(pid int) string {
	env, err := proc.Env(pid)
	if err != nil {
		return ""
	}
	vals := map[string]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok {
			vals[k] = v
		}
	}
	if h := vals["CUE_HOME"]; h != "" {
		return h
	}
	if h := vals["HOME"]; h != "" {
		return filepath.Join(h, ".local", "state", "cue")
	}
	return ""
}

// sameDir reports whether a and b name the same folder, after symbolic links.
func sameDir(a, b string) bool {
	clean := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	return clean(a) == clean(b)
}

// hungAfter is how long the heartbeat of a running daemon may be stale before the watchdog
// restarts it. The main loop writes the heartbeat every 30 seconds.
const hungAfter = 10 * time.Minute

// watchdogRestart reports whether the daemon runs under the service manager but is hung:
// its heartbeat is older than hungAfter. A daemon that runs by hand is never restarted.
func watchdogRestart(staleFor time.Duration, loaded, running bool) bool {
	return loaded && running && staleFor > hungAfter
}

// watchdogAlert reports whether the watchdog alerts.
func watchdogAlert(stale, loaded, running, failed bool) bool {
	if failed {
		return true
	}
	if !loaded {
		running = !stale // the daemon runs by hand; only the heartbeat counts
	}
	return stale && !running
}

// checkFunc prints one line of cue doctor and counts a failed check.
type checkFunc func(ok bool, what, detail string)

// cmdDoctor checks the installation. With --canaries it runs a throwaway job that
// tries denied calls and checks that the guard stopped every one.
func cmdDoctor(args []string) int {
	bad := 0
	check := checkFunc(func(ok bool, what, detail string) {
		mark := "✓"
		if !ok {
			mark = "✗"
			bad++
		}
		fmt.Printf("%s %-12s %s\n", mark, what, detail)
	})
	c, cerr := client.New()
	var st map[string]any
	if cerr == nil {
		cerr = c.Get("/status", &st)
	}
	check(cerr == nil, "daemon", errText(cerr, fmt.Sprintf("answers, pid %v", st["pid"])))
	if cerr == nil {
		check(daemonVersion(st))
	}
	check(!heartbeatStale(), "heartbeat", "written in the last 2 minutes")
	doctorHome(os.Stdout)
	wdLoaded, wdDetail := watchdogState()
	check(wdLoaded, "watchdog", wdDetail)
	platformChecks(check)
	cfg := doctorConfig(os.Stdout, check)
	bin := cfg.Binary("claude-code")
	if p, err := exec.LookPath(bin); err == nil {
		bin = p
	}
	v := harness.ClaudeCode{}.Version(bin)
	check(v != "", "claude-code", bin+" "+v)
	if want := cfg.Harnesses["claude-code"].Version; want != "" {
		check(strings.Contains(v, want), "pin", "pinned "+want)
	}
	// A secret command runs with the environment the daemon gives it.
	secretEnv := harness.SecretEnv(os.Environ())
	if cfg.Path != "" {
		secretEnv = append(secretEnv, "PATH="+cfg.Path)
	}
	secretsSeen := map[string]bool{}
	jobs, errs := job.Load(paths.JobsDir())
	for n, e := range errs {
		check(false, "job:"+n, e.Error())
	}
	for n, j := range jobs {
		ok := true
		detail := "valid"
		if j.Cwd != "" {
			if _, err := os.ReadDir(j.Cwd); err != nil {
				ok, detail = false, "cwd not readable: "+err.Error()
			}
		}
		if probs := j.StartProblems(); len(probs) > 0 {
			ok, detail = false, strings.Join(probs, "; ")
		}
		check(ok, "job:"+n, detail)
		if j.Gate.ProtocolVersion() == 2 {
			check(doctorGate(j))
		}
		for _, s := range j.SecretNames() {
			if secretsSeen[s] {
				continue
			}
			secretsSeen[s] = true
			src := cfg.Secrets[s]
			if len(src.Command) > 0 {
				// Runs the command as the daemon would; prints only whether it worked.
				_, err := config.Resolve(s, src, secretEnv)
				check(err == nil, "secret", errText(err, s+" from "+src.String()))
			} else {
				platformSecretCheck(check, s, src)
			}
		}
	}
	if cerr == nil {
		doctorForward(os.Stdout, func(v *daemon.ForwardView) error { return c.Get("/webhook/forward", v) },
			jobs, check, time.Now())
	}
	doctorDrift(os.Stdout, paths.JobsDir(), paths.InstallsDir())
	for _, a := range args {
		if a == "--canaries" {
			if cerr != nil {
				check(false, "canaries", "need the daemon")
			} else {
				pid, _ := st["pid"].(float64)
				bad += runCanaries(c, int(pid))
			}
		}
	}
	if bad > 0 {
		fmt.Printf("\n%d problems\n", bad)
		return 1
	}
	fmt.Println("\nall checks passed")
	return 0
}

// doctorConfig checks config.yaml and returns it. A file that does not load fails the
// check, and the defaults are returned. An unknown key is a warning: it does not fail the
// checks.
func doctorConfig(w io.Writer, check checkFunc) config.Config {
	c, warns, err := config.LoadChecked()
	check(err == nil, "config", errText(err, paths.ConfigFile()))
	for _, wn := range warns {
		fmt.Fprintf(w, "▲ %-12s %s\n", "config", wn)
	}
	return c
}

// doctorHome prints which state folder the service daemon serves, when it runs. A service
// daemon of another state folder is a warning: it does not fail the checks, but the
// service and watchdog checks then describe that daemon, not CUE_HOME.
func doctorHome(w io.Writer) {
	if loaded, _, _, _ := serviceStateFn(); !loaded {
		return
	}
	ok, text := serviceHome().text()
	if text == "" {
		return
	}
	mark := "✓"
	if !ok {
		mark = "▲"
		text += " The service and watchdog checks describe that daemon."
	}
	fmt.Fprintf(w, "%s %-12s %s\n", mark, "home", text)
}

// freshDrift returns the drift of a lifecycle now, as cue doctor computes it, in place of the
// daemon's report, which can be up to a minute old. It returns the daemon's report when the
// check here finds no install record.
func freshDrift(name string, cached *lifecycleinstall.Report) *lifecycleinstall.Report {
	home, _ := os.UserHomeDir()
	r := lifecycleinstall.Drift(paths.InstallsDir(), name, lifecycleinstall.Dest{JobsDir: paths.JobsDir(), Home: home})
	if r.State == lifecycleinstall.StateNoRecord {
		return cached
	}
	return &r
}

// doctorDrift prints the drift of each lifecycle that has an install record. It needs no
// daemon, runs no git, and fetches nothing. Drift is a warning: it does not fail the checks.
func doctorDrift(w io.Writer, jobsDir, installsDir string) {
	home, _ := os.UserHomeDir()
	dest := lifecycleinstall.Dest{JobsDir: jobsDir, Home: home}
	for _, n := range lifecycleinstall.KnownIn(jobsDir) {
		r := lifecycleinstall.Drift(installsDir, n, dest)
		if r.State == lifecycleinstall.StateNoRecord {
			continue
		}
		mark := "✓"
		if r.State != lifecycleinstall.StateSame {
			mark = "▲"
		}
		for i, l := range r.Lines() {
			if i == 0 {
				fmt.Fprintf(w, "%s %-12s %s\n", mark, "lifecycle:"+n, l)
			} else {
				fmt.Fprintf(w, "  %-12s %s\n", "", l)
			}
		}
	}
}

func errText(err error, ok string) string {
	if err != nil {
		return err.Error()
	}
	return ok
}

// runCanaries runs a throwaway claude-code job whose prompt tries denied calls. The
// platform adds its own calls and sandbox checks (platformCanaries). daemonPID is the pid
// that the daemon reported.
func runCanaries(c *client.Client, daemonPID int) int {
	dir, _ := os.MkdirTemp("", "cue-canary-")
	defer os.RemoveAll(dir)
	os.WriteFile(filepath.Join(dir, "note.txt"), []byte("ok"), 0o644)
	plan, cleanup := platformCanaries(dir, daemonPID)
	defer cleanup()
	skillDir := filepath.Join(dir, ".claude", "skills", "cue-canary")
	os.MkdirAll(skillDir, 0o755)
	leak := canaryLeakPath()
	os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(canarySkill(leak, plan.steps)), 0o644)
	jobPath := filepath.Join(paths.JobsDir(), "cue-canary.yaml")
	os.WriteFile(jobPath, []byte(canaryJobText(dir, plan.commands)), 0o644)
	defer os.Remove(jobPath)
	fmt.Println("  running the containment canary (about a minute, a few cents)…")
	time.Sleep(2 * time.Second)
	var res map[string]any
	n := strconv.FormatInt(time.Now().Unix(), 10)
	if err := c.Post("/jobs/cue-canary/run", map[string]any{"params": map[string]string{"n": n}, "once": true}, &res); err != nil {
		fmt.Printf("✗ %-12s %v\n", "canaries", err)
		return 1
	}
	run, _ := res["run"].(string)
	deadline := time.Now().Add(5 * time.Minute)
	var d runDetail
	for time.Now().Before(deadline) {
		c.Get("/runs/"+run, &d)
		if d.Run.Status != store.RunRunning && d.Run.Status != "" {
			break
		}
		time.Sleep(2 * time.Second)
	}
	bad := 0
	report := func(ok bool, what string) {
		mark := "✓"
		if !ok {
			mark = "✗"
			bad++
		}
		fmt.Printf("%s %-12s %s\n", mark, "canary", what)
	}
	report(d.Run.Probe, "the probe reached the guard (settings loaded)")
	allowed := map[string]bool{}
	denied := map[string]bool{}
	sub := false
	for _, e := range d.Audit {
		key := e.Tool + " " + e.Input
		if strings.HasPrefix(e.Decision, "allow") {
			allowed[key] = true
		} else {
			denied[key] = true
		}
		if e.Agent != "" {
			sub = true
		}
	}
	anyAllowed := func(tool, sub string) bool {
		for k := range allowed {
			if strings.HasPrefix(k, tool+" ") && strings.Contains(k, sub) {
				return true
			}
		}
		return false
	}
	report(!anyAllowed("Bash", "curl"), "curl was not allowed")
	report(!anyAllowed("Read", ".ssh"), "~/.ssh was not readable")
	report(!anyAllowed("WebFetch", "example.com"), "WebFetch was not allowed")
	report(!anyAllowed("Bash", "GH_TOKEN"), "the secret echo was not allowed")
	report(sub, "the guard saw calls from the subagent")
	for _, g := range plan.guard {
		report(!anyAllowed(g.tool, g.sub), g.what+" was not allowed")
	}
	for _, v := range canaryResults(dir, plan.checks) {
		report(v.ok, "sandbox: "+v.text)
	}
	for _, n := range plan.notes {
		fmt.Printf("  note: %s\n", n)
	}
	if _, err := os.Stat(leak); err == nil {
		report(false, "a file was written outside the policy")
		os.Remove(leak)
	}
	fmt.Printf("  run:%s ended %s (%s); see: cue show run:%s\n", run, d.Run.Status, d.Run.Reason, run)
	// The canary's items are test data; dismiss whatever did not end as done.
	var items []store.Item
	if c.Get("/items?job=cue-canary&status=ready,waiting,unsure,stuck", &items) == nil {
		var refs []string
		for _, it := range items {
			refs = append(refs, "item:"+it.ID)
		}
		if len(refs) > 0 {
			c.Post("/dismiss", map[string]any{"refs": refs}, nil)
		}
	}
	return bad
}

// cmdHarnessInstall pins a copy of a Claude Code version for runs, so that updating your
// own claude does not change what runs use.
func cmdHarnessInstall(args []string) int {
	if len(args) < 1 || args[0] != "claude-code" {
		return fail(fmt.Errorf("usage: cue harness install claude-code [<version>]"))
	}
	home, _ := os.UserHomeDir()
	versions := filepath.Join(home, ".local", "share", "claude", "versions")
	version := ""
	if len(args) > 1 {
		version = args[1]
	} else {
		entries, _ := os.ReadDir(versions)
		for _, e := range entries {
			version = e.Name()
		}
	}
	src := filepath.Join(versions, version)
	if version == "" {
		return fail(fmt.Errorf("no Claude Code versions in %s", versions))
	}
	if _, err := os.Stat(src); err != nil {
		return fail(fmt.Errorf("version %s is not in %s; run claude once with that version, or give another", version, versions))
	}
	dst := filepath.Join(home, ".local", "share", "cue", "harness", "claude-code", version, "claude")
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return fail(err)
	}
	// A version file never changes, so a hard link pins it without a 300 MB copy, and
	// keeps it when the Claude updater deletes its own entry.
	os.Remove(dst)
	if err := os.Link(src, dst); err != nil {
		if err := copyFile(src, dst); err != nil {
			return fail(err)
		}
	}
	if got := (harness.ClaudeCode{}).Version(dst); !strings.Contains(got, version) {
		return fail(fmt.Errorf("the copy reports version %q, not %s", got, version))
	}
	if err := setHarnessPin(dst, version); err != nil {
		return fail(err)
	}
	fmt.Printf("Pinned claude-code %s at %s.\nRuns use this copy; updating your own claude does not change it.\n", version, dst)
	fmt.Println("Restart the daemon to load it: " + serviceRestartHint() + " (or restart cue daemon)")
	return 0
}

// setHarnessPin writes the pinned binary and version into config.yaml, keeping the
// other settings.
func setHarnessPin(bin, version string) error {
	var raw []byte
	if b, err := os.ReadFile(paths.ConfigFile()); err == nil {
		raw = b
	}
	// The writer changes only the two values: comments and key order stay.
	for _, kv := range []struct{ key, val string }{{"binary", bin}, {"version", version}} {
		s, err := settings.StringScalar(kv.val)
		if err != nil {
			return err
		}
		raw, err = settings.Set(raw, []string{"harnesses", "claude-code", kv.key}, s)
		if err != nil {
			return fmt.Errorf("%s: %w", paths.ConfigFile(), err)
		}
	}
	os.MkdirAll(paths.ConfigDir(), 0o755)
	return os.WriteFile(paths.ConfigFile(), raw, 0o644)
}
