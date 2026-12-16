package daemon

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/card"
	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/harness"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/lifecycleinstall"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/proc"
	"github.com/victorfrederiknielsen/cue/internal/settings"
	"github.com/victorfrederiknielsen/cue/internal/stats"
	"github.com/victorfrederiknielsen/cue/internal/store"
	"github.com/victorfrederiknielsen/cue/internal/version"
)

// hub fans out change events to SSE clients.
type hub struct {
	mu   sync.Mutex
	subs map[chan string]bool
}

func newHub() *hub { return &hub{subs: map[chan string]bool{}} }

func (h *hub) publish(kind, ref string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	msg := kind + " " + ref
	for c := range h.subs {
		select {
		case c <- msg:
		default:
		}
	}
}

func (h *hub) subscribe() chan string {
	c := make(chan string, 64)
	h.mu.Lock()
	h.subs[c] = true
	h.mu.Unlock()
	return c
}

func (h *hub) unsubscribe(c chan string) {
	h.mu.Lock()
	delete(h.subs, c)
	h.mu.Unlock()
}

// JobView is a job as the API shows it.
type JobView struct {
	Name    string         `json:"name"`
	Loaded  bool           `json:"loaded"`
	Error   string         `json:"error,omitempty"`
	State   store.JobState `json:"state"`
	Trigger string         `json:"trigger"`
	Gate    string         `json:"gate"`
	Harness string         `json:"harness"`
	// Description is the job's description; a job that does not load has none.
	Description string          `json:"description,omitempty"`
	Mode        string          `json:"mode"`
	Egress      int             `json:"egress"`
	Running     []string        `json:"running"`
	CostToday   float64         `json:"cost_today"`
	DailyCost   float64         `json:"daily_cost"`
	Manual      bool            `json:"manual"`
	Webhook     bool            `json:"webhook,omitempty"`
	Params      map[string]bool `json:"params,omitempty"`
	Counts      map[string]int  `json:"counts"`
	File        string          `json:"file"`
	Priority    string          `json:"priority,omitempty"`
	MaxRuns     int             `json:"max_runs,omitempty"`
	MaxQueue    int             `json:"max_queue,omitempty"`
	// Queued counts the job's items and replies that wait; QueuePos and QueueWhy are
	// those of its first queue entry.
	Queued   int    `json:"queued"`
	QueuePos int    `json:"queue_pos,omitempty"`
	QueueWhy string `json:"queue_why,omitempty"`
	// GateNote says why the last due gate check did not run, such as a full queue.
	GateNote string `json:"gate_note,omitempty"`
	// Lifecycle is the lifecycle that lists the job, and Stage its 1-based stage. A job of a
	// broken lifecycle has Lifecycle and no Stage.
	Lifecycle string `json:"lifecycle,omitempty"`
	Stage     int    `json:"stage,omitempty"`
	// Sources is set only by GET /jobs/{job}, never by GET /jobs.
	Sources *Sources `json:"sources,omitempty"`
	// Card is the job's card. Like Sources, only GET /jobs/{job} sets it.
	Card *card.Card `json:"card,omitempty"`
}

// Sources carries the values of one job with their origin.
type Sources struct {
	Vars    []Source `json:"vars,omitempty"`
	Secrets []Source `json:"secrets,omitempty"`
	Cwd     *Source  `json:"cwd,omitempty"`
	// Model is set when a lifecycle sets model. Limit lists each limit key that a lifecycle sets.
	Model *Source  `json:"model,omitempty"`
	Limit []Source `json:"limit,omitempty"`
}

// Source is one value of a job and where it came from.
type Source struct {
	Name  string `json:"name"`
	Value string `json:"value,omitempty"` // empty for a secret
	From  string `json:"from"`            // "lifecycle" or "job"
	Hides string `json:"hides,omitempty"` // the shared value that a job value hides
}

// LifecycleView is a lifecycle as the API shows it.
type LifecycleView struct {
	Name        string `json:"name"`
	File        string `json:"file"`
	Description string `json:"description,omitempty"`
	// Error is the load failure of a broken lifecycle. A broken lifecycle has Jobs and no
	// Stages and no shared values.
	Error    string            `json:"error,omitempty"`
	Problems []string          `json:"problems,omitempty"` // handover failures
	Jobs     []string          `json:"jobs"`               // in stage order
	Vars     map[string]string `json:"vars,omitempty"`
	Cwd      string            `json:"cwd,omitempty"`
	Model    string            `json:"model,omitempty"`
	Limit    map[string]string `json:"limit,omitempty"`   // key to text; empty when the lifecycle sets no limit
	Secrets  []string          `json:"secrets,omitempty"` // names only
	Stages   []StageView       `json:"stages,omitempty"`
	// Drift says how the installed files differ from their source folder. It is nil when the
	// lifecycle has no install record, or before the first check.
	Drift *lifecycleinstall.Report `json:"drift,omitempty"`
}

// StageView is one stage of a lifecycle. Approve and Then are empty when the lifecycle has a
// handover problem.
type StageView struct {
	Job     string   `json:"job"`
	Stage   int      `json:"stage"`
	Approve string   `json:"approve,omitempty"`
	Then    []string `json:"then,omitempty"`
	// Kinds are the item kinds of the job's gate. A job with no protocol 2 gate, a job whose
	// types are not read yet, and a lifecycle with a handover problem have none.
	Kinds []KindView `json:"kinds,omitempty"`
}

// KindView is one item kind of a gate.
type KindView struct {
	Name string `json:"name"`
	Doc  string `json:"doc,omitempty"`
}

// JobResult is what a lifecycle pause or resume did to one job.
type JobResult struct {
	Job      string   `json:"job"`
	Result   string   `json:"result"`              // paused, already_paused, resumed, not_paused, stays_paused, held, or failed
	PausedBy string   `json:"paused_by,omitempty"` // for stays_paused: "hand" or "lifecycle:<x>"
	Holds    []string `json:"holds,omitempty"`     // for held: the holds that stay
	Running  []string `json:"running,omitempty"`   // run IDs that keep going
	Error    string   `json:"error,omitempty"`     // for failed
}

// LifecycleResult is the answer of POST /lifecycles/{name}/pause and /resume.
type LifecycleResult struct {
	Lifecycle string      `json:"lifecycle"`
	Verb      string      `json:"verb"` // pause or resume
	Jobs      []JobResult `json:"jobs"` // in stage order
}

// The words of JobResult.Result.
const (
	ResultPaused        = "paused"
	ResultAlreadyPaused = "already_paused"
	ResultResumed       = "resumed"
	ResultNotPaused     = "not_paused"
	ResultStaysPaused   = "stays_paused"
	ResultHeld          = "held"
	ResultFailed        = "failed"
)

// jobSources returns the values of a loaded job with their origin, or nil when the job has
// no origin. It reads the merged job and never a secret value.
func jobSources(j *job.Job) *Sources {
	if len(j.Origin) == 0 {
		return nil
	}
	s := &Sources{}
	for _, k := range sortedKeys(j.Vars) {
		from := j.Origin["vars."+k]
		if from == "" {
			continue
		}
		s.Vars = append(s.Vars, Source{Name: k, Value: j.Vars[k], From: from, Hides: j.Origin["hides.vars."+k]})
	}
	if from := j.Origin["cwd"]; from != "" {
		s.Cwd = &Source{Name: "cwd", Value: j.Cwd, From: from, Hides: j.Origin["hides.cwd"]}
	}
	if from := j.Origin["model"]; from != "" {
		s.Model = &Source{Name: "model", Value: j.Model, From: from, Hides: j.Origin["hides.model"]}
	}
	limitVals := settings.JobValues(j)
	for _, r := range settings.RowsFor(settings.LevelLifecycle) {
		if !strings.HasPrefix(r.Key, "limit.") {
			continue
		}
		if from := j.Origin[r.Key]; from != "" {
			s.Limit = append(s.Limit, Source{Name: r.Key, Value: limitVals[r.Key], From: from, Hides: j.Origin["hides."+r.Key]})
		}
	}
	if j.Gate != nil {
		for _, e := range j.Gate.Env {
			if from := j.Origin["gate.env."+e]; from != "" {
				s.Secrets = append(s.Secrets, Source{Name: e, From: from})
			}
		}
	}
	return s
}

func (d *Daemon) jobView(name string, q QueueView) JobView {
	v := JobView{Name: name, Counts: map[string]int{}, File: paths.JobsDir() + "/" + name + ".yaml"}
	v.State, _ = d.Store.Job(name)
	d.mu.Lock()
	v.Error = d.jobErrs[name]
	d.mu.Unlock()
	v.Lifecycle, v.Stage = d.lifecycleOf(name)
	if j, ok := d.Job(name); ok {
		v.Loaded = true
		switch {
		case j.Trigger.Cron != "":
			v.Trigger = "cron " + j.Trigger.Cron
		case j.Trigger.Every != 0:
			v.Trigger = "every " + shortDuration(j.Trigger.Every.D())
		case j.Trigger.Webhook == nil:
			v.Trigger = "manual"
		}
		if j.Trigger.Webhook != nil {
			v.Webhook = true
			v.Trigger = strings.TrimPrefix(v.Trigger+" + webhook", " + ")
		}
		switch {
		case j.Gate == nil:
			v.Gate = "none"
		case j.Gate.File != "":
			v.Gate = "kit"
		case len(j.Gate.Command) > 0:
			v.Gate = "command"
		default:
			v.Gate = "model"
		}
		v.Harness, v.Mode, v.Egress = j.Harness, j.Permission, len(j.Policy.Egress)
		v.Description = j.Description
		v.DailyCost = j.Limit.DailyCost
		v.Priority, v.MaxRuns, v.MaxQueue = j.Limit.Priority, j.Limit.MaxRuns, j.Limit.MaxQueue
		v.Manual = len(j.Params) > 0
		v.Params = map[string]bool{}
		for k, p := range j.Params {
			v.Params[k] = p.Required
		}
	}
	runs, _ := d.Store.Runs(name, []string{store.RunRunning}, 20)
	for _, r := range runs {
		v.Running = append(v.Running, r.ID)
	}
	v.CostToday = d.Store.CostToday(name)
	for _, e := range q.Entries {
		if e.Job != name {
			continue
		}
		if e.Kind == QGate {
			if e.Pos == 0 {
				v.GateNote = e.Why
			}
			continue
		}
		if v.QueueWhy == "" {
			v.QueuePos, v.QueueWhy = e.Pos, e.Why
		}
		if e.Kind == QReply {
			v.Queued++
		} else {
			v.Queued += e.Items
		}
	}
	rows, _ := d.Store.DB.Query(`SELECT status, COUNT(*) FROM items WHERE job=? GROUP BY status`, name)
	if rows != nil {
		for rows.Next() {
			var s string
			var n int
			rows.Scan(&s, &n)
			v.Counts[s] = n
		}
		rows.Close()
	}
	return v
}

func (d *Daemon) serveAPI() (*http.Server, error) {
	sock := paths.ControlSocket()
	os.Remove(sock)
	l, err := net.Listen("unix", sock)
	if err != nil {
		return nil, err
	}
	os.Chmod(sock, 0o600)
	mux := http.NewServeMux()
	d.routes(mux)
	srv := &http.Server{Handler: d.auth(mux), ConnContext: func(ctx context.Context, c net.Conn) context.Context {
		return context.WithValue(ctx, connKey{}, c)
	}}
	go srv.Serve(l)
	return srv, nil
}

type connKey struct{}

// The process lookups of auth, as variables so that a test can make them fail.
var (
	peerPIDFn = proc.PeerPID
	procGetFn = proc.Get
)

// auth checks the client token and refuses callers inside a run. It fails closed: a
// caller that it cannot identify is refused.
func (d *Daemon) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, ok := r.Context().Value(connKey{}).(net.Conn)
		if !ok {
			http.Error(w, "cannot identify the caller", http.StatusForbidden)
			return
		}
		pid, err := peerPIDFn(c)
		if err != nil {
			http.Error(w, "cannot identify the caller", http.StatusForbidden)
			return
		}
		if shimOf := d.shimRun(pid); shimOf != "" {
			// A shim may only fetch its own run's secrets.
			if r.Method != http.MethodGet || r.URL.Path != "/secrets/"+shimOf {
				http.Error(w, "a shim can only read its own run's secrets", http.StatusForbidden)
				return
			}
		} else if d.callerInRun(pid) {
			http.Error(w, "callers inside a run cannot use the control socket", http.StatusForbidden)
			return
		}
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+d.token)) != 1 {
			http.Error(w, "bad token", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// shimRun returns the run whose shim is pid, or "".
func (d *Daemon) shimRun(pid int) string {
	runs, _ := d.Store.ActiveRuns()
	for _, r := range runs {
		if r.ShimPID == pid && proc.Alive(r.ShimPID, r.ShimStart) {
			return r.ID
		}
	}
	return ""
}

// callerInRun reports whether pid belongs to a running run. It answers true when the
// process table has no entry for pid, because then the caller is not identified.
//
// A process belongs to a run when it has CUE_RUN_ID, when it or an ancestor is the run's
// shim or a process that the shim tracked (the same PID and start value), or when its
// process group is the group of a tracked process. The last two find a process whose
// parent exited: its parent is then 1, but it keeps its process group.
func (d *Daemon) callerInRun(pid int) bool {
	if proc.EnvValue(pid, "CUE_RUN_ID") != "" {
		return true
	}
	p, err := procGetFn(pid)
	if err != nil {
		return true
	}
	runs, _ := d.Store.ActiveRuns()
	if len(runs) == 0 {
		return false
	}
	shims := map[int]bool{}
	tracked := map[int]int64{}
	for _, r := range runs {
		shims[r.ShimPID] = true
		ps, _ := d.Store.Processes(r.ID)
		for _, tp := range ps {
			tracked[tp.PID] = tp.Start
		}
	}
	// The harness leads its own process group. A group keeps its ID while a member lives,
	// so the system does not give that ID to a new process. A leader that has exited, or
	// that is still the tracked process, makes the caller part of the run.
	if start, ok := tracked[p.PGID]; ok && p.PGID > 1 {
		if g, err := procGetFn(p.PGID); err != nil || g.Start == start {
			return true
		}
	}
	cur := p
	for i := 0; i < 64 && cur.PID > 1; i++ {
		if shims[cur.PID] {
			return true
		}
		if start, ok := tracked[cur.PID]; ok && start == cur.Start {
			return true
		}
		nxt, err := procGetFn(cur.PPID)
		if err != nil {
			break
		}
		cur = nxt
	}
	return false
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func body(r *http.Request, v any) error {
	if r.Body == nil {
		return nil
	}
	err := json.NewDecoder(r.Body).Decode(v)
	if errors.Is(err, errEOF) || err != nil && err.Error() == "EOF" {
		return nil
	}
	return err
}

var errEOF = errors.New("EOF")

// pathWildcards returns the names of the wildcards in a route pattern, such as job in
// "POST /jobs/{job}/pause".
func pathWildcards(pattern string) []string {
	var out []string
	for _, seg := range strings.Split(pattern, "/") {
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			out = append(out, strings.TrimSuffix(seg[1:len(seg)-1], "..."))
		}
	}
	return out
}

// wildcardNouns names the value of a wildcard in an error.
var wildcardNouns = map[string]string{"job": "job name", "name": "name", "hold": "hold name", "id": "ID", "run": "run ID"}

// checkPathValues wraps the handler of a route. It answers 400 when a path value of the
// route is not a valid name (job.ValidName): no route gets a value such as "../x", "a/b",
// or "", which the mux makes from an escaped path such as /jobs/..%2Fx.
func checkPathValues(pattern string, fn http.HandlerFunc) http.HandlerFunc {
	names := pathWildcards(pattern)
	if len(names) == 0 {
		return fn
	}
	return func(w http.ResponseWriter, r *http.Request) {
		for _, n := range names {
			if v := r.PathValue(n); !job.ValidName(v) {
				noun := wildcardNouns[n]
				if noun == "" {
					noun = n
				}
				fail(w, 400, fmt.Errorf("%q is not a valid %s", v, noun))
				return
			}
		}
		fn(w, r)
	}
}

// routes registers the control API. Every route goes through checkPathValues.
func (d *Daemon) routes(mux *http.ServeMux) {
	handle := func(pattern string, fn http.HandlerFunc) { mux.HandleFunc(pattern, checkPathValues(pattern, fn)) }
	handle("GET /status", func(w http.ResponseWriter, r *http.Request) {
		q := d.Queue("")
		cfg := d.cfg()
		writeJSON(w, map[string]any{"pid": os.Getpid(), "version": version.String(), "runs": d.Store.RunningCount(""), "cost_today": d.Store.CostToday(""),
			"max_runs": cfg.MaxRuns, "daily_cost": cfg.DailyCost, "inbox": len(d.Inbox()), "harness_holds": d.HarnessHolds(),
			"config_error": d.configError(),
			"running":      q.Running, "slots": q.Slots, "queued": q.Queued, "borrowed": q.Borrowed, "gates": q.Gates,
			"max_gates": q.MaxGates, "max_runs_per_hour": q.MaxRunsPerHour, "runs_last_hour": q.RunsLastHour})
	})
	handle("GET /queue", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, d.Queue(r.URL.Query().Get("job")))
	})
	handle("GET /why", func(w http.ResponseWriter, r *http.Request) {
		v, err := d.Why(r.URL.Query().Get("ref"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		writeJSON(w, v)
	})
	handle("GET /jobs", func(w http.ResponseWriter, r *http.Request) {
		q := d.Queue("")
		var out []JobView
		for _, n := range d.jobNames() {
			out = append(out, d.jobView(n, q))
		}
		writeJSON(w, out)
	})
	handle("GET /jobs/{job}", func(w http.ResponseWriter, r *http.Request) {
		if err := d.knownJob(r.PathValue("job")); err != nil {
			fail(w, 404, err)
			return
		}
		v := d.jobView(r.PathValue("job"), d.Queue(r.PathValue("job")))
		if j, ok := d.Job(v.Name); ok {
			v.Sources = jobSources(j)
			v.Card = d.jobCard(r.Context(), j)
		}
		writeJSON(w, v)
	})
	handle("GET /lifecycles", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, d.lifecycleViews())
	})
	handle("GET /board", func(w http.ResponseWriter, r *http.Request) {
		b, err := d.Board(r.URL.Query().Get("lifecycle"), r.URL.Query().Get("all") == "1", time.Now())
		if err != nil {
			fail(w, 404, err)
			return
		}
		writeJSON(w, b)
	})
	handle("POST /lifecycles/{name}/pause", func(w http.ResponseWriter, r *http.Request) {
		res, err := d.pauseLifecycle(r.PathValue("name"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		d.events.publish("jobs", "")
		writeJSON(w, res)
	})
	handle("POST /lifecycles/{name}/resume", func(w http.ResponseWriter, r *http.Request) {
		res, err := d.resumeLifecycle(r.PathValue("name"), r.URL.Query().Get("over_budget") == "1")
		if err != nil {
			fail(w, 404, err)
			return
		}
		d.events.publish("jobs", "")
		d.poke()
		writeJSON(w, res)
	})
	handle("POST /reload", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Lifecycle string   `json:"lifecycle"`
			Mark      []string `json:"mark"`
			// Announce maps a file name to the hash of the bytes that the caller writes to it.
			// The setting log line says tui for a change with that hash.
			Announce map[string]string `json:"announce"`
		}
		if err := body(r, &req); err != nil {
			fail(w, 400, err)
			return
		}
		d.announce(req.Announce)
		d.reloadJobs()
		if req.Lifecycle != "" {
			d.markNewJobs(req.Lifecycle, req.Mark)
		}
		d.events.publish("jobs", "")
		d.poke()
		d.mu.Lock()
		loaded, lifecycles := len(d.jobs), len(d.lifecycles)
		d.mu.Unlock()
		writeJSON(w, map[string]int{"jobs": loaded, "lifecycles": lifecycles})
	})
	handle("POST /jobs/{job}/pause", func(w http.ResponseWriter, r *http.Request) {
		if err := d.knownJob(r.PathValue("job")); err != nil {
			fail(w, 404, err)
			return
		}
		d.Store.EnsureJob(r.PathValue("job"))
		d.Store.SetPaused(r.PathValue("job"), true)
		d.events.publish("jobs", "")
		writeJSON(w, map[string]bool{"ok": true})
	})
	handle("POST /jobs/{job}/resume", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("job")
		if _, ok := d.Job(name); !ok {
			fail(w, 404, fmt.Errorf("job %s is not loaded", name))
			return
		}
		d.Store.SetPaused(name, false)
		if r.URL.Query().Get("over_budget") == "1" {
			d.clearBudgetHold(name)
		}
		d.resetNextCheck(name)
		d.events.publish("jobs", "")
		d.poke()
		writeJSON(w, map[string]bool{"ok": true})
	})
	handle("POST /pause-all", func(w http.ResponseWriter, r *http.Request) {
		for _, n := range d.jobNames() {
			d.Store.SetPaused(n, true)
		}
		d.events.publish("jobs", "")
		writeJSON(w, map[string]bool{"ok": true})
	})
	handle("POST /resume-all", func(w http.ResponseWriter, r *http.Request) {
		for _, n := range d.jobNames() {
			if _, ok := d.Job(n); ok {
				d.Store.SetPaused(n, false)
			}
		}
		d.events.publish("jobs", "")
		d.poke()
		writeJSON(w, map[string]bool{"ok": true})
	})
	handle("POST /jobs/{job}/holds/{hold}/clear", func(w http.ResponseWriter, r *http.Request) {
		if err := d.ClearHold(r.PathValue("job"), r.PathValue("hold")); err != nil {
			fail(w, 400, err)
			return
		}
		d.events.publish("jobs", "")
		d.poke()
		writeJSON(w, map[string]bool{"ok": true})
	})
	handle("POST /jobs/{job}/holds/budget/release", func(w http.ResponseWriter, r *http.Request) {
		res, err := d.ReleaseBudgetHold(r.PathValue("job"))
		if err != nil {
			fail(w, 400, err)
			return
		}
		d.events.publish("jobs", "")
		d.poke()
		writeJSON(w, res)
	})
	handle("POST /jobs/{job}/run", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Params   map[string]string `json:"params"`
			SkipGate bool              `json:"skip_gate"`
			Force    bool              `json:"force"`
			Once     bool              `json:"once"`
		}
		if err := body(r, &req); err != nil {
			fail(w, 400, err)
			return
		}
		res, err := d.RunNow(r.PathValue("job"), req.Params, req.SkipGate, req.Force, req.Once)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, res)
	})
	handle("POST /jobs/{job}/check", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := d.Job(r.PathValue("job")); !ok {
			fail(w, 404, fmt.Errorf("job %s is not loaded", r.PathValue("job")))
			return
		}
		writeJSON(w, d.check(r.PathValue("job"), "check", true, store.ManualNone))
	})
	handle("POST /jobs/{job}/guard-test", func(w http.ResponseWriter, r *http.Request) {
		var c guard.Call
		if err := body(r, &c); err != nil {
			fail(w, 400, err)
			return
		}
		dec, err := d.GuardTest(r.PathValue("job"), c)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, dec)
	})
	handle("POST /jobs/{job}/remove", func(w http.ResponseWriter, r *http.Request) {
		res, err := d.RemoveJob(r.PathValue("job"))
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, res)
	})
	handle("GET /jobs/{job}/cursor", func(w http.ResponseWriter, r *http.Request) {
		c, v, exists, types := d.Store.CursorState(r.PathValue("job"))
		writeJSON(w, map[string]any{"cursor": c, "version": v, "exists": exists, "types": types})
	})
	handle("POST /jobs/{job}/cursor/reset", func(w http.ResponseWriter, r *http.Request) {
		if err := d.knownJob(r.PathValue("job")); err != nil {
			fail(w, 404, err)
			return
		}
		d.Store.ResetCursor(r.PathValue("job"))
		writeJSON(w, map[string]bool{"ok": true})
	})
	handle("POST /jobs/{job}/fire", func(w http.ResponseWriter, r *http.Request) {
		var req HookRequest
		if err := body(r, &req); err != nil {
			fail(w, 400, err)
			return
		}
		if len(req.Data) > MaxHookBody {
			fail(w, 413, fmt.Errorf("the data is over %d bytes", MaxHookBody))
			return
		}
		if err := CheckHookIDs(req.Event, req.Delivery); err != nil {
			fail(w, 400, err)
			return
		}
		if len(req.Data) == 0 {
			req.Data = json.RawMessage("{}")
		}
		req.Source = "fire"
		writeJSON(w, d.Deliver(r.PathValue("job"), req))
	})
	handle("GET /jobs/{job}/deliveries", func(w http.ResponseWriter, r *http.Request) {
		ds, _ := d.Store.Deliveries(r.PathValue("job"), atoi(r.URL.Query().Get("limit"), 50))
		writeJSON(w, ds)
	})
	handle("GET /jobs/{job}/checks", func(w http.ResponseWriter, r *http.Request) {
		if err := d.knownJob(r.PathValue("job")); err != nil {
			fail(w, 404, err)
			return
		}
		cs, _ := d.Store.Checks(r.PathValue("job"), atoi(r.URL.Query().Get("limit"), 50))
		writeJSON(w, cs)
	})
	handle("GET /items/{id}/checks", func(w http.ResponseWriter, r *http.Request) {
		if _, err := d.Store.Item(r.PathValue("id")); err != nil {
			fail(w, 404, err)
			return
		}
		cs, err := d.Store.ItemChecks(r.PathValue("id"), atoi(r.URL.Query().Get("limit"), 50))
		if err != nil {
			fail(w, 500, err)
			return
		}
		// The store gives the newest first; the route gives the oldest first.
		slices.Reverse(cs)
		if cs == nil {
			cs = []store.GateCheck{}
		}
		writeJSON(w, cs)
	})
	handle("GET /items", func(w http.ResponseWriter, r *http.Request) {
		var st []string
		if s := r.URL.Query().Get("status"); s != "" {
			st = strings.Split(s, ",")
		}
		if err := store.CheckStatuses("item", st, store.ItemStatuses); err != nil {
			fail(w, 400, err)
			return
		}
		its, _ := d.Store.Items(r.URL.Query().Get("job"), st, atoi(r.URL.Query().Get("limit"), 200))
		d.withCounters(its)
		writeJSON(w, its)
	})
	handle("GET /items/{id}", func(w http.ResponseWriter, r *http.Request) {
		it, err := d.Store.Item(r.PathValue("id"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		if p, ok := d.Store.LatestProgress(it.ID); ok {
			it.Progress = &p
		}
		one := []store.Item{it}
		d.withCounters(one)
		writeJSON(w, one[0])
	})
	handle("POST /retry", func(w http.ResponseWriter, r *http.Request) {
		var req struct{ Ref string }
		body(r, &req)
		msg, err := d.Retry(req.Ref)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "message": msg})
	})
	handle("GET /clean", func(w http.ResponseWriter, r *http.Request) {
		older, err := d.parseOlder(r.URL.Query().Get("older"))
		if err != nil {
			fail(w, 400, err)
			return
		}
		entries := d.CleanList(older)
		var total int64
		for _, e := range entries {
			if e.Hint == "" {
				total += e.Size
			}
		}
		writeJSON(w, map[string]any{"older": older.String(), "entries": entries, "total": total})
	})
	handle("POST /clean", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Ref     string
			Older   string
			Entries []CleanRef
		}
		if err := body(r, &req); err != nil {
			fail(w, 400, err)
			return
		}
		switch {
		case len(req.Entries) > 0 && req.Ref == "":
			res, err := d.CleanDelete(CleanRequest{Older: req.Older, Entries: req.Entries})
			if err != nil {
				fail(w, 400, err)
				return
			}
			d.events.publish("items", "")
			writeJSON(w, res)
		case req.Ref != "" && len(req.Entries) == 0:
			if err := d.CleanItem(strings.TrimPrefix(req.Ref, "item:")); err != nil {
				fail(w, 400, err)
				return
			}
			writeJSON(w, map[string]bool{"ok": true})
		default:
			fail(w, 400, errors.New("give either ref or entries"))
		}
	})
	handle("POST /dismiss", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Refs []string `json:"refs"`
		}
		body(r, &req)
		for _, ref := range req.Refs {
			if err := d.Dismiss(ref); err != nil {
				fail(w, 400, err)
				return
			}
		}
		d.events.publish("items", "")
		writeJSON(w, map[string]bool{"ok": true})
	})
	handle("GET /runs", func(w http.ResponseWriter, r *http.Request) {
		var st []string
		if s := r.URL.Query().Get("status"); s != "" {
			st = strings.Split(s, ",")
		}
		if err := store.CheckStatuses("run", st, store.RunStatuses); err != nil {
			fail(w, 400, err)
			return
		}
		runs, _ := d.Store.RunsContext(r.Context(), r.URL.Query().Get("job"), st, atoi(r.URL.Query().Get("limit"), 100))
		writeJSON(w, runs)
	})
	handle("GET /runs/{id}", func(w http.ResponseWriter, r *http.Request) {
		run, err := d.Store.RunContext(r.Context(), r.PathValue("id"))
		if err != nil {
			fail(w, 404, err)
			return
		}
		items, _ := d.Store.RunItems(run.ID)
		d.withCounters(items)
		chain, _ := d.Store.Chain(run.ID)
		audit, _ := d.Store.Audit("", run.ID, 500)
		procs, _ := d.Store.Processes(run.ID)
		use, _ := d.Store.Usage(run.ID)
		writeJSON(w, map[string]any{"run": run, "items": items, "chain": chain, "audit": audit, "processes": procs,
			"dir": paths.RunDir(run.ID), "usage": use})
	})
	handle("POST /runs/{id}/reply", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Answers map[string]string `json:"answers"`
			Message string            `json:"message"`
			Wait    bool              `json:"wait"`
		}
		if err := body(r, &req); err != nil {
			fail(w, 400, err)
			return
		}
		id, err := d.Reply(r.PathValue("id"), req.Answers, req.Message, req.Wait)
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, map[string]string{"run": id})
	})
	handle("POST /runs/{id}/attach", func(w http.ResponseWriter, r *http.Request) {
		res, err := d.PrepareAttach(r.PathValue("id"))
		if err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, res)
	})
	handle("POST /attaches/{id}/register", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			PID int `json:"pid"`
		}
		body(r, &req)
		if err := d.RegisterAttach(r.PathValue("id"), req.PID); err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	handle("POST /runs/{id}/cancel", func(w http.ResponseWriter, r *http.Request) {
		if err := d.Cancel(r.PathValue("id")); err != nil {
			fail(w, 400, err)
			return
		}
		writeJSON(w, map[string]bool{"ok": true})
	})
	handle("GET /inbox", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, d.Inbox())
	})
	handle("GET /audit", func(w http.ResponseWriter, r *http.Request) {
		a, _ := d.Store.Audit(r.URL.Query().Get("job"), r.URL.Query().Get("run"), atoi(r.URL.Query().Get("limit"), 200))
		writeJSON(w, a)
	})
	handle("GET /stats", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		since, err := stats.ParseSince(q.Get("since"))
		if err != nil {
			fail(w, 400, err)
			return
		}
		rep, err := stats.Build(d.Store, stats.Filter{Job: q.Get("job"), Item: q.Get("item"), Since: since, Day: q.Get("day")}, time.Now())
		if err != nil {
			fail(w, 500, err)
			return
		}
		for i := range rep.Checks {
			if j, ok := d.Job(rep.Checks[i].Job); ok && j.Trigger.Webhook != nil {
				rep.Checks[i].Push = true
			}
		}
		writeJSON(w, rep)
	})
	handle("GET /webhook/forward", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, d.forwardStatus(time.Now()))
	})
	handle("GET /harnesses", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, d.HarnessHolds())
	})
	handle("POST /harnesses/{name}/probe", func(w http.ResponseWriter, r *http.Request) {
		name := r.PathValue("name")
		if _, err := harness.Get(name); err != nil {
			fail(w, 404, fmt.Errorf("no harness %s", name))
			return
		}
		_, held := d.HarnessHolds()[name]
		lastProbe[name] = time.Time{}
		d.probeHarnesses()
		writeJSON(w, map[string]bool{"ok": true, "held": held})
	})
	handle("GET /secrets/{run}", func(w http.ResponseWriter, r *http.Request) {
		d.secretsFor(w, r.PathValue("run"), r.URL.Query().Get("name"))
	})
	handle("GET /events", func(w http.ResponseWriter, r *http.Request) {
		fl, ok := w.(http.Flusher)
		if !ok {
			fail(w, 500, errors.New("no streaming"))
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		c := d.events.subscribe()
		defer d.events.unsubscribe(c)
		fmt.Fprintf(w, "data: hello\n\n")
		fl.Flush()
		ping := time.NewTicker(15 * time.Second)
		defer ping.Stop()
		for {
			select {
			case <-r.Context().Done():
				return
			case m := <-c:
				fmt.Fprintf(w, "data: %s\n\n", m)
				fl.Flush()
			case <-ping.C:
				fmt.Fprintf(w, ": ping\n\n")
				fl.Flush()
			}
		}
	})
}

// secretsFor gives a run's shim the values of the secrets its job names, or only the
// named one when name is set.
func (d *Daemon) secretsFor(w http.ResponseWriter, runID, name string) {
	run, err := d.Store.Run(runID)
	if err != nil {
		fail(w, 404, err)
		return
	}
	if run.Status != store.RunRunning {
		fail(w, 400, fmt.Errorf("run %s is not running", runID))
		return
	}
	j, ok := d.Job(run.Job)
	if !ok {
		fail(w, 404, fmt.Errorf("job %s is not loaded", run.Job))
		return
	}
	names := j.Policy.Env
	if name != "" {
		if !slices.Contains(names, name) {
			fail(w, 400, fmt.Errorf("job %s does not name secret %s", run.Job, name))
			return
		}
		names = []string{name}
	}
	out := map[string]string{}
	for _, n := range names {
		v, err := d.Secret(n)
		if err != nil && name != "" {
			// The error of a grant reaches the agent through cue exec, so the error of the
			// source, with a command's stderr, goes only to the daemon log.
			d.logf("run %s: secret %s: %v", runID, n, err)
			fail(w, 400, fmt.Errorf("the source of secret %s failed; the daemon log has the error", n))
			return
		}
		if err != nil {
			fail(w, 400, err)
			return
		}
		out[n] = v
	}
	writeJSON(w, out)
}

func shortDuration(d time.Duration) string {
	switch {
	case d%(24*time.Hour) == 0:
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	case d%time.Hour == 0:
		return fmt.Sprintf("%dh", d/time.Hour)
	case d%time.Minute == 0:
		return fmt.Sprintf("%dm", d/time.Minute)
	}
	return d.String()
}

func atoi(s string, def int) int {
	if n, err := strconv.Atoi(s); err == nil && n > 0 {
		return n
	}
	return def
}
