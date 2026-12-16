package job

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// LifecycleSuffix ends the name of a lifecycle file. The job loader skips these files.
const LifecycleSuffix = ".lifecycle.yaml"

// IsLifecycleFile reports whether a file name is a lifecycle file.
func IsLifecycleFile(name string) bool { return strings.HasSuffix(name, LifecycleSuffix) }

// LifecycleLimit holds the limit keys that a lifecycle shares. A zero value means that the
// lifecycle does not set the key. The keys limit.key and limit.unreported are not shared.
type LifecycleLimit struct {
	MaxRuns     int      `yaml:"max_runs" json:"max_runs,omitempty"`
	MaxItems    int      `yaml:"max_items" json:"max_items,omitempty"`
	MaxAttempts int      `yaml:"max_attempts" json:"max_attempts,omitempty"`
	MaxRequeues int      `yaml:"max_requeues" json:"max_requeues,omitempty"`
	MaxQueue    int      `yaml:"max_queue" json:"max_queue,omitempty"`
	WaitingTTL  Duration `yaml:"waiting_ttl" json:"waiting_ttl,omitempty"`
	Timeout     Duration `yaml:"timeout" json:"timeout,omitempty"`
	MaxCost     float64  `yaml:"max_cost" json:"max_cost,omitempty"`
	DailyCost   float64  `yaml:"daily_cost" json:"daily_cost,omitempty"`
	Priority    string   `yaml:"priority" json:"priority,omitempty"`
}

// Lifecycle is one lifecycle file: a named group of jobs with shared values and the
// handovers between them. It has no policy, gate, trigger, or command key. Its model and
// limit keys need version 2.
type Lifecycle struct {
	Name        string `yaml:"name" json:"name"`
	File        string `yaml:"-" json:"file"`
	Version     int    `yaml:"version" json:"version"`
	Description string `yaml:"description" json:"description,omitempty"`
	// Model is the model of each job that sets none.
	Model string `yaml:"model" json:"model,omitempty"`
	// Limit holds the limits that each job without its own value gets.
	Limit *LifecycleLimit `yaml:"limit" json:"limit,omitempty"`
	// RawVars is the vars block as written. Vars gives each var as a string.
	RawVars map[string]any    `yaml:"vars" json:"-"`
	Vars    map[string]string `yaml:"-" json:"vars,omitempty"`
	varErrs []string
	Cwd     string `yaml:"cwd" json:"cwd,omitempty"`
	// Repo is the owner/name that each stage job with trigger.webhook and no repo works on.
	Repo string `yaml:"repo" json:"repo,omitempty"`
	// Secrets names secrets that cue appends to gate.env of each listed job that has a
	// protocol 2 gate.
	Secrets []string `yaml:"secrets" json:"secrets,omitempty"`
	Stages  []Stage  `yaml:"stages" json:"stages"`
}

// Stage is one job of a lifecycle and its handover.
type Stage struct {
	Job string `yaml:"job" json:"job"`
	// Approve is a label: merge, review, or none.
	Approve string   `yaml:"approve" json:"approve"`
	Then    []string `yaml:"then" json:"then"`
}

// Jobs returns the job names in stage order.
func (l *Lifecycle) Jobs() []string {
	out := make([]string, 0, len(l.Stages))
	for _, s := range l.Stages {
		out = append(out, s.Job)
	}
	return out
}

// Handovers returns the number of then targets.
func (l *Lifecycle) Handovers() int {
	n := 0
	for _, s := range l.Stages {
		n += len(s.Then)
	}
	return n
}

// LifecycleName returns the lifecycle name that a file name gives.
func LifecycleName(path string) string {
	return strings.TrimSuffix(filepath.Base(path), LifecycleSuffix)
}

// LoadLifecycleFile reads one lifecycle file and checks the rules that need no other file:
// the version, the name, the vars, the secret names, and the stage entries.
func LoadLifecycleFile(path string) (*Lifecycle, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	l, err := LoadLifecycleBytes(filepath.Base(path), raw)
	if err != nil {
		return nil, err
	}
	l.File = path
	return l, nil
}

// LoadLifecycleBytes is LoadLifecycleFile for the bytes of a file called file (such as
// "dev-cue.lifecycle.yaml"). It reads no file. file gives the name for the messages and for
// the name check.
func LoadLifecycleBytes(file string, raw []byte) (*Lifecycle, error) {
	l := &Lifecycle{}
	dec := yaml.NewDecoder(strings.NewReader(string(raw)))
	dec.KnownFields(true)
	if err := dec.Decode(l); err != nil {
		// A file from a newer cue can have keys that this cue does not know. Say so in place of
		// the yaml key error.
		var v struct {
			Version int `yaml:"version"`
		}
		if yaml.Unmarshal(raw, &v) == nil && v.Version > 2 {
			return nil, fmt.Errorf("%s: version %d needs a newer cue (this cue reads 1 and 2)", file, v.Version)
		}
		return nil, fmt.Errorf("%s: %w", file, err)
	}
	l.File = file
	l.Vars, l.varErrs = varStrings(l.RawVars)
	if problems := l.Validate(); len(problems) > 0 {
		return nil, fmt.Errorf("%s: %s", file, strings.Join(problems, "; "))
	}
	return l, nil
}

// Validate returns the load problems of a lifecycle (rules 1 and 2 without the check that the
// job files exist), or nil.
func (l *Lifecycle) Validate() []string {
	var p []string
	hasNew := l.Model != "" || l.Limit != nil
	switch {
	case l.Version != 1 && l.Version != 2:
		p = append(p, "version must be 1 or 2")
	case l.Version == 1 && l.Model != "":
		p = append(p, "model needs version: 2")
	case l.Version == 1 && l.Limit != nil:
		p = append(p, "limit needs version: 2")
	case l.Version == 2 && !hasNew:
		p = append(p, "version 2 is for a lifecycle that sets model or limit")
	}
	if err := CheckModelName(l.Model); err != nil {
		p = append(p, "model: "+err.Error())
	}
	if lim := l.Limit; lim != nil {
		p = append(p, lim.validate()...)
	}
	if want := LifecycleName(l.File); l.File != "" && l.Name != want {
		p = append(p, fmt.Sprintf("name %q must equal the file name %q", l.Name, want))
	}
	p = append(p, l.varErrs...)
	if l.Repo != "" {
		if err := ValidRepo(l.Repo); err != nil {
			p = append(p, err.Error())
		}
	}
	for _, s := range l.Secrets {
		if !envName.MatchString(s) {
			p = append(p, fmt.Sprintf("secrets: %q is not an environment variable name", s))
		}
	}
	if len(l.Stages) == 0 {
		p = append(p, "stages must list at least one job")
	}
	seen := map[string]bool{}
	for _, s := range l.Stages {
		switch {
		case s.Job == "":
			p = append(p, "a stage needs job")
		case strings.HasSuffix(s.Job, ".lifecycle"):
			p = append(p, fmt.Sprintf("stage %q: a job name cannot end in .lifecycle", s.Job))
		case seen[s.Job]:
			p = append(p, fmt.Sprintf("job %q appears twice in stages", s.Job))
		}
		seen[s.Job] = true
		switch s.Approve {
		case "merge", "review", "none":
		default:
			p = append(p, fmt.Sprintf("stage %q: approve must be merge, review, or none, not %q", s.Job, s.Approve))
		}
	}
	sort.Strings(p)
	return p
}

// validate returns the problems of the shared limit values.
func (lim *LifecycleLimit) validate() []string {
	var p []string
	for _, n := range []struct {
		key string
		v   int
	}{
		{"max_runs", lim.MaxRuns}, {"max_items", lim.MaxItems}, {"max_attempts", lim.MaxAttempts},
		{"max_requeues", lim.MaxRequeues}, {"max_queue", lim.MaxQueue},
	} {
		if n.v < 0 {
			p = append(p, fmt.Sprintf("limit.%s must not be negative", n.key))
		}
	}
	if lim.WaitingTTL < 0 {
		p = append(p, "limit.waiting_ttl must not be negative")
	}
	if lim.Timeout < 0 {
		p = append(p, "limit.timeout must not be negative")
	}
	if !ValidDollars(lim.MaxCost) {
		p = append(p, "limit.max_cost must be a number of dollars, 0 or more")
	}
	if !ValidDollars(lim.DailyCost) {
		p = append(p, "limit.daily_cost must be a number of dollars, 0 or more")
	}
	switch lim.Priority {
	case "", "high", "normal", "low":
	default:
		p = append(p, fmt.Sprintf("limit.priority must be high, normal, or low, not %q", lim.Priority))
	}
	return p
}

// CheckJobFiles returns a problem for each stage whose job file is not in dir (rule 2).
func (l *Lifecycle) CheckJobFiles(dir string) []string {
	var p []string
	for _, s := range l.Stages {
		if s.Job == "" {
			continue
		}
		if _, err := os.Stat(filepath.Join(dir, s.Job+".yaml")); err != nil {
			p = append(p, fmt.Sprintf("stage %q: no job file %s.yaml in %s", s.Job, s.Job, dir))
		}
	}
	return p
}

// CheckHandovers returns the handover problems (rules 4 to 6). jobs holds the loaded jobs. A
// job that is not in jobs did not load, and its own error says why, so cue skips the checks
// that need it.
func (l *Lifecycle) CheckHandovers(jobs map[string]*Job) []string {
	var p []string
	pos := map[string]int{}
	for i, s := range l.Stages {
		pos[s.Job] = i
	}
	names := l.Jobs()
	for i, s := range l.Stages {
		for _, t := range s.Then {
			at, ok := pos[t]
			switch {
			case !ok:
				msg := fmt.Sprintf("stage %q hands over to %q: no such job", s.Job, t)
				if near := nearest(t, names); near != "" {
					msg += fmt.Sprintf("; did you mean %q?", near)
				}
				p = append(p, msg)
				continue
			case at <= i:
				p = append(p, fmt.Sprintf("stage %q hands over to %q: it must come later in stages", s.Job, t))
				continue
			}
			if j, ok := jobs[t]; ok && !j.Trigger.StartableByHandover() {
				p = append(p, fmt.Sprintf("stage %q hands over to %q: its trigger has no every, no cron, and no webhook that takes push", s.Job, t))
			}
		}
		if j, ok := jobs[s.Job]; ok {
			switch {
			case s.Approve == "none" && j.Gate != nil:
				p = append(p, fmt.Sprintf("stage %q: approve none needs a job with no gate", s.Job))
			case s.Approve != "none" && j.Gate == nil:
				p = append(p, fmt.Sprintf("stage %q: approve %s needs a job with a gate", s.Job, s.Approve))
			}
		}
	}
	sort.Strings(p)
	return p
}

// StartableByHandover reports whether a trigger can start a job after a handover: it has
// every, cron, or a webhook that takes push events.
func (t Trigger) StartableByHandover() bool {
	if t.Every != 0 || t.Cron != "" {
		return true
	}
	w := t.Webhook
	return w != nil && (len(w.Events) == 0 || slices.Contains(w.Events, "push"))
}

// nearest returns the name in names that is at most 2 edits from s, or "".
func nearest(s string, names []string) string {
	best, bestD := "", 3
	for _, n := range names {
		if d := editDistance(s, n); d < bestD {
			best, bestD = n, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev = cur
	}
	return prev[len(rb)]
}

// Lifecycles is the result of reading every lifecycle file in a folder.
type Lifecycles struct {
	// OK holds the lifecycles that passed the load rules (1 to 3), by name.
	OK map[string]*Lifecycle
	// Errs holds the load failure of each broken lifecycle, by name.
	Errs map[string]error
	// Listed holds the jobs that each lifecycle lists, also for a broken one when its stages
	// can be read.
	Listed map[string][]string
	// Files holds the path of each lifecycle file, by name.
	Files map[string]string
	owner map[string]*Lifecycle
}

// LoadLifecycles reads every *.lifecycle.yaml file in dir and applies the load rules: each
// file passes rules 1 and 2, and no job is in two lifecycles (rule 3). A job in two lifecycles
// fails both, and gets neither.
func LoadLifecycles(dir string) *Lifecycles {
	s := &Lifecycles{
		OK: map[string]*Lifecycle{}, Errs: map[string]error{}, Listed: map[string][]string{},
		Files: map[string]string{}, owner: map[string]*Lifecycle{},
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return s
	}
	claims := map[string][]string{} // job -> lifecycle names
	for _, e := range entries {
		if e.IsDir() || !IsLifecycleFile(e.Name()) {
			continue
		}
		name := LifecycleName(e.Name())
		path := filepath.Join(dir, e.Name())
		s.Files[name] = path
		l, err := LoadLifecycleFile(path)
		if err == nil {
			if probs := l.CheckJobFiles(dir); len(probs) > 0 {
				err = fmt.Errorf("%s: %s", e.Name(), strings.Join(probs, "; "))
			}
		}
		s.Listed[name] = listedJobs(path)
		if err != nil {
			s.Errs[name] = err
			continue
		}
		s.OK[name] = l
		for _, j := range l.Jobs() {
			claims[j] = append(claims[j], name)
		}
	}
	for _, j := range sortedKeys(claims) {
		names := claims[j]
		if len(names) < 2 {
			continue
		}
		for _, n := range names {
			var others []string
			for _, o := range names {
				if o != n {
					others = append(others, o)
				}
			}
			delete(s.OK, n)
			prev := ""
			if old, ok := s.Errs[n]; ok {
				prev = old.Error() + "; "
			}
			s.Errs[n] = fmt.Errorf("%s%s: job %q is also in lifecycle %s", prev, filepath.Base(s.Files[n]), j, strings.Join(others, ", "))
		}
	}
	for _, l := range s.OK {
		for _, j := range l.Jobs() {
			s.owner[j] = l
		}
	}
	return s
}

// For returns the lifecycle that lists a job and loaded without a load failure, or nil.
func (s *Lifecycles) For(job string) *Lifecycle {
	if s == nil {
		return nil
	}
	return s.owner[job]
}

// Broken returns the broken lifecycle that lists a job, and its failure, or "" and nil.
func (s *Lifecycles) Broken(job string) (string, error) {
	if s == nil {
		return "", nil
	}
	for _, name := range sortedKeys(s.Errs) {
		if slices.Contains(s.Listed[name], job) {
			return name, s.Errs[name]
		}
	}
	return "", nil
}

// LoadNamed loads the job dir/<name>.yaml with the lifecycle that lists it. A job that a
// broken lifecycle lists does not load.
func LoadNamed(dir, name string) (*Job, error) {
	lcs := LoadLifecycles(dir)
	if lc, cause := lcs.Broken(name); cause != nil {
		return nil, fmt.Errorf("%s.yaml: lifecycle:%s is broken: %v", name, lc, cause)
	}
	return LoadFileIn(filepath.Join(dir, name+".yaml"), lcs.For(name))
}

// mergeModelLimit gives the job the model and limit values of the lifecycle where the job has
// the zero value. A key that the lifecycle sets gets an Origin entry: lifecycle when the
// lifecycle gave the value, job when the job's own value wins. hides.<key> holds the
// lifecycle value that a job value hides.
func (j *Job) mergeModelLimit(l *Lifecycle) {
	if l.Model != "" {
		if j.Model == "" {
			j.Model = l.Model
			j.Origin["model"] = "lifecycle"
		} else {
			j.Origin["model"] = "job"
			j.Origin["hides.model"] = l.Model
		}
	}
	lim := l.Limit
	if lim == nil {
		return
	}
	pick := func(key string, set, own bool, give func(), text string) {
		if !set {
			return
		}
		if own {
			j.Origin["limit."+key] = "job"
			j.Origin["hides.limit."+key] = text
			return
		}
		give()
		j.Origin["limit."+key] = "lifecycle"
	}
	jl := &j.Limit
	pick("max_runs", lim.MaxRuns != 0, jl.MaxRuns != 0, func() { jl.MaxRuns = lim.MaxRuns }, strconv.Itoa(lim.MaxRuns))
	pick("max_items", lim.MaxItems != 0, jl.MaxItems != 0, func() { jl.MaxItems = lim.MaxItems }, strconv.Itoa(lim.MaxItems))
	pick("max_attempts", lim.MaxAttempts != 0, jl.MaxAttempts != 0, func() { jl.MaxAttempts = lim.MaxAttempts }, strconv.Itoa(lim.MaxAttempts))
	pick("max_requeues", lim.MaxRequeues != 0, jl.MaxRequeues != 0, func() { jl.MaxRequeues = lim.MaxRequeues }, strconv.Itoa(lim.MaxRequeues))
	pick("max_queue", lim.MaxQueue != 0, jl.MaxQueue != 0, func() { jl.MaxQueue = lim.MaxQueue }, strconv.Itoa(lim.MaxQueue))
	pick("waiting_ttl", lim.WaitingTTL != 0, jl.WaitingTTL != 0, func() { jl.WaitingTTL = lim.WaitingTTL }, lim.WaitingTTL.D().String())
	pick("timeout", lim.Timeout != 0, jl.Timeout != 0, func() { jl.Timeout = lim.Timeout }, lim.Timeout.D().String())
	pick("max_cost", lim.MaxCost != 0, jl.MaxCost != 0, func() { jl.MaxCost = lim.MaxCost }, strconv.FormatFloat(lim.MaxCost, 'f', -1, 64))
	pick("daily_cost", lim.DailyCost != 0, jl.DailyCost != 0, func() { jl.DailyCost = lim.DailyCost }, strconv.FormatFloat(lim.DailyCost, 'f', -1, 64))
	pick("priority", lim.Priority != "", jl.Priority != "", func() { jl.Priority = lim.Priority }, lim.Priority)
}

// listedJobs reads only the stages of a file, without the strict key check, so that a
// file with a bad key still names its jobs.
func listedJobs(path string) []string {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var v struct {
		Stages []struct {
			Job string `yaml:"job"`
		} `yaml:"stages"`
	}
	if yaml.Unmarshal(raw, &v) != nil {
		return nil
	}
	var out []string
	for _, s := range v.Stages {
		if s.Job != "" {
			out = append(out, s.Job)
		}
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// merge gives a job the values of its lifecycle, before the defaults and the checks. A job's
// own value wins. Origin records where each shared value came from.
func (j *Job) merge(l *Lifecycle) {
	j.Lifecycle = l.Name
	j.Origin = map[string]string{}
	if len(l.RawVars) > 0 && j.RawVars == nil {
		j.RawVars = map[string]any{}
	}
	for _, k := range sortedKeys(l.RawVars) {
		if _, own := j.RawVars[k]; own {
			j.Origin["vars."+k] = "job"
			j.Origin["hides.vars."+k] = l.Vars[k]
			continue
		}
		j.RawVars[k] = l.RawVars[k]
		j.Origin["vars."+k] = "lifecycle"
	}
	for k := range j.RawVars {
		if _, ok := j.Origin["vars."+k]; !ok {
			j.Origin["vars."+k] = "job"
		}
	}
	j.mergeModelLimit(l)
	if l.Cwd != "" {
		if j.Cwd == "" {
			j.Cwd = l.Cwd
			j.Origin["cwd"] = "lifecycle"
		} else {
			j.Origin["cwd"] = "job"
			j.Origin["hides.cwd"] = l.Cwd
		}
	} else if j.Cwd != "" {
		j.Origin["cwd"] = "job"
	}
	if wh := j.Trigger.Webhook; wh != nil {
		if l.Repo != "" {
			if wh.Repo == "" {
				wh.Repo = l.Repo
				j.Origin["repo"] = "lifecycle"
			} else {
				j.Origin["repo"] = "job"
				j.Origin["hides.repo"] = l.Repo
			}
		} else if wh.Repo != "" {
			j.Origin["repo"] = "job"
		}
	}
	// Only a protocol 2 gate reads gate.env; a job without a gate gets no secrets.
	if j.Gate != nil && j.Gate.ProtocolVersion() == 2 {
		for _, e := range j.Gate.Env {
			j.Origin["gate.env."+e] = "job"
		}
		for _, s := range l.Secrets {
			if !slices.Contains(j.Gate.Env, s) {
				j.Gate.Env = append(j.Gate.Env, s)
				j.Origin["gate.env."+s] = "lifecycle"
			}
		}
	}
}
