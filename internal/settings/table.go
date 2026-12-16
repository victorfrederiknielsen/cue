// Package settings is the table of settings that the app can change, and the code that
// changes one value in the file that holds it. The TUI rows, the checks, the confirms, and
// the setting log line all read the table.
package settings

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/job"
)

// Level is where a setting lives.
type Level int

const (
	LevelJob Level = iota
	LevelGlobal
	LevelLifecycle
)

// Kind is the type of a setting, and so its check.
type Kind int

const (
	KindInt      Kind = iota // a whole number; Row.Min is the least
	KindDollars              // a dollar amount above 0
	KindDuration             // such as 30m or 7d
	KindText                 // any one line of text
	KindModel                // a model name
	KindCron                 // a cron expression
	KindPriority             // one of job.Priorities
	KindChoice               // one of PermissionModes
	KindPath                 // a folder: absolute, or ~/
	KindPolicy               // the string lists of job.Policy, named by Row.Group
	KindList                 // a list of names, one entry for each line of a form
	KindServers              // MCP servers, one for each line of a form
)

// PermissionModes are the modes that a job may set, in the order of the form's message.
var PermissionModes = []string{"auto", "ask", "plan", "dontAsk"}

// Row is one setting that the app edits.
type Row struct {
	Level   Level
	Key     string // the key path, such as limit.daily_cost
	Kind    Kind
	Min     int    // KindInt: the least value
	Desc    string // one line for the detail block
	Default string // what the row shows when the file does not set the key
	// ClearIsNone is true for a dollar row: no key means no limit, so "none" clears it.
	ClearIsNone bool
	// ZeroIsNone is true for a number row where 0 means no limit and shows as "none".
	ZeroIsNone bool
	// Cap is true for a global cap whose raise asks for a confirm.
	Cap bool
	// Cost is true for a lifecycle row that can raise the cost: a raise asks for a confirm.
	Cost bool
	// Widens is true for a row that can widen what a run reaches: its change can ask for the
	// typed name of the confirm.
	Widens bool
	// Group names the lists of a KindPolicy row, in the order of the form.
	Group []string
}

// PolicyGroup is the lists of job.Policy that the policy form edits, in the order of the form.
var PolicyGroup = []string{"read", "write", "commands", "skills", "agents", "mcp", "repos", "web", "hosts", "env"}

// PolicyOther lists the fields of job.Policy that the policy form does not edit. They are not
// lists of names: an egress rule is an object, and a spike or a test rule is an object, and a TLS flag is not a list.
// write_instructions is a list, but it lets a run change the instructions of later runs, so it stays in the file.
var PolicyOther = map[string]string{
	"egress":             "edit in file",
	"spike":              "edit in file",
	"test":               "edit in file",
	"system_tls":         "edit in file",
	"max_egress":         "edit in file",
	"write_instructions": "edit in file",
}

// Path returns the key path as a list.
func (r Row) Path() []string { return strings.Split(r.Key, ".") }

// Rows is the table of this version.
var Rows = []Row{
	{Level: LevelGlobal, Key: "max_runs", Kind: KindInt, Min: 1, Default: "4", Cap: true,
		Desc: "runs and replies at once, for all jobs"},
	{Level: LevelGlobal, Key: "max_gates", Kind: KindInt, Min: 1, Default: "2",
		Desc: "model gate checks at once"},
	{Level: LevelGlobal, Key: "max_runs_per_hour", Kind: KindInt, Min: 0, ZeroIsNone: true, Default: "none", Cap: true,
		Desc: "runs that start in an hour, for all jobs; none means no limit"},
	{Level: LevelGlobal, Key: "daily_cost", Kind: KindDollars, Default: "$20", Cap: true,
		Desc: "USD a day, for all jobs together"},
	{Level: LevelGlobal, Key: "notify", Kind: KindText, Default: "grouped",
		Desc: "how cue notifies you; this version does not read it"},
	{Level: LevelGlobal, Key: "keep_runs", Kind: KindDuration, Default: "30d",
		Desc: "how long cue keeps the folders of ended runs"},

	// The job rows follow the order of the Settings screen: the budget first.
	{Level: LevelJob, Key: "limit.daily_cost", Kind: KindDollars, ClearIsNone: true, Default: "none",
		Desc: "USD a day for this job"},
	{Level: LevelJob, Key: "limit.max_runs", Kind: KindInt, Min: 0, Default: "1",
		Desc: "runs of this job at once"},
	{Level: LevelJob, Key: "limit.max_cost", Kind: KindDollars, ClearIsNone: true, Default: "none",
		Desc: "USD for one run"},
	{Level: LevelJob, Key: "limit.timeout", Kind: KindDuration, Default: "20m",
		Desc: "time limit of one run"},
	{Level: LevelJob, Key: "model", Kind: KindModel, Default: "default",
		Desc: "the model of a run; default uses the harness default"},
	{Level: LevelJob, Key: "trigger.every", Kind: KindDuration, Default: "none",
		Desc: "time between gate checks"},
	{Level: LevelJob, Key: "trigger.cron", Kind: KindCron, Default: "none",
		Desc: "cron expression of the gate checks"},
	{Level: LevelJob, Key: "gate.model", Kind: KindModel, Default: "none",
		Desc: "the model of a model gate"},
	{Level: LevelJob, Key: "limit.max_items", Kind: KindInt, Min: 0, Default: "20",
		Desc: "items that one gate check may add"},
	{Level: LevelJob, Key: "limit.max_attempts", Kind: KindInt, Min: 0, Default: "3",
		Desc: "attempts for one item"},
	{Level: LevelJob, Key: "limit.max_requeues", Kind: KindInt, Min: 0, Default: "5",
		Desc: "times one item may go back to the queue"},
	{Level: LevelJob, Key: "limit.max_queue", Kind: KindInt, Min: 0, Default: "50",
		Desc: "ready items that the job keeps"},
	{Level: LevelJob, Key: "limit.waiting_ttl", Kind: KindDuration, Default: "7d",
		Desc: "how long an item waits for an answer"},
	{Level: LevelJob, Key: "limit.priority", Kind: KindPriority, Default: "normal",
		Desc: "order in the queue: high, normal, or low"},

	// The rows that widen a run. A change that adds to what a run reaches asks for a name.
	{Level: LevelJob, Key: "permission", Kind: KindChoice, Widens: true, Default: "auto",
		Desc: "how a run asks before it acts: auto, ask, plan, or dontAsk · widens what a run may do"},
	{Level: LevelJob, Key: "policy", Kind: KindPolicy, Widens: true, Group: PolicyGroup, Default: "none",
		Desc: "what a run may read, write, run, and reach · widens what a run may do"},
	{Level: LevelJob, Key: "cwd", Kind: KindPath, Widens: true, Default: "none",
		Desc: "the folder where a run starts · widens what a run may do"},
	{Level: LevelJob, Key: "gate.env", Kind: KindList, Widens: true, Default: "none",
		Desc: "the secrets that the gate may read · widens what a run may do"},
	{Level: LevelJob, Key: "mcp_servers", Kind: KindServers, Widens: true, Default: "none",
		Desc: "the MCP servers that a run starts · widens what a run may do"},

	// The lifecycle rows give a value to each job of the lifecycle that sets none. A count of 0
	// means that the lifecycle does not set the key, so the least count is 1.
	{Level: LevelLifecycle, Key: "model", Kind: KindModel, Default: "default", Cost: true,
		Desc: "the model of each job that sets none"},
	{Level: LevelLifecycle, Key: "limit.daily_cost", Kind: KindDollars, ClearIsNone: true, Default: "none", Cost: true,
		Desc: "USD a day for each job"},
	{Level: LevelLifecycle, Key: "limit.max_runs", Kind: KindInt, Min: 1, Default: "1", Cost: true,
		Desc: "runs of a job at once"},
	{Level: LevelLifecycle, Key: "limit.max_cost", Kind: KindDollars, ClearIsNone: true, Default: "none", Cost: true,
		Desc: "USD for one run"},
	{Level: LevelLifecycle, Key: "limit.timeout", Kind: KindDuration, Default: "20m", Cost: true,
		Desc: "time limit of one run"},
	{Level: LevelLifecycle, Key: "limit.max_items", Kind: KindInt, Min: 1, Default: "20", Cost: true,
		Desc: "items that one check may add"},
	{Level: LevelLifecycle, Key: "limit.max_attempts", Kind: KindInt, Min: 1, Default: "3", Cost: true,
		Desc: "attempts for one item"},
	{Level: LevelLifecycle, Key: "limit.max_requeues", Kind: KindInt, Min: 1, Default: "5", Cost: true,
		Desc: "times an item may requeue"},
	{Level: LevelLifecycle, Key: "limit.max_queue", Kind: KindInt, Min: 1, Default: "50", Cost: true,
		Desc: "ready items that a job keeps"},
	{Level: LevelLifecycle, Key: "limit.waiting_ttl", Kind: KindDuration, Default: "7d",
		Desc: "how long an item waits for an answer"},
	{Level: LevelLifecycle, Key: "limit.priority", Kind: KindPriority, Default: "normal",
		Desc: "queue order: high, normal, or low"},
	{Level: LevelLifecycle, Key: "cwd", Kind: KindPath, Widens: true, Default: "none",
		Desc: "the folder where a run of each job that sets none starts · widens what a run may do"},
}

// RowsFor returns the rows of one level, in table order.
func RowsFor(l Level) []Row {
	var out []Row
	for _, r := range Rows {
		if r.Level == l {
			out = append(out, r)
		}
	}
	return out
}

// Lookup returns the row for a level and key.
func Lookup(l Level, key string) (Row, bool) {
	for _, r := range Rows {
		if r.Level == l && r.Key == key {
			return r, true
		}
	}
	return Row{}, false
}

// Other lists each field of the job and config types that is not a row, with the reason.
// The drift test fails when a field is in neither list.
var Other = map[string]string{
	// stay in the file by design
	"harness":           "edit in file",
	"skill":             "edit in file",
	"plugins":           "edit in file",
	"command":           "edit in file",
	"gate.command":      "edit in file",
	"gate.prompt":       "edit in file",
	"gate.file":         "edit in file",
	"gate.runtime":      "edit in file",
	"gate.protocol":     "edit in file",
	"gate.hosts":        "edit in file",
	"gate.tools":        "edit in file",
	"gate.max_turns":    "edit in file",
	"gate.timeout":      "edit in file",
	"gate.hook_timeout": "edit in file",
	"trigger.webhook":   "edit in file",
	"repo":              "edit in file",
	"path":              "edit in file",
	"harnesses":         "edit in file",
	"secrets":           "edit in file",
	"webhooks":          "edit in file",
	"limit.counters":    "edit in file",
	// 0 to 10: a row has a minimum but no maximum, so the app would save a value the job refuses.
	"limit.max_revisions": "edit in file",
	// not a setting
	"version":          "not a setting",
	"name":             "not a setting",
	"stages":           "edit in file",
	"description":      "not a setting",
	"args":             "not a setting",
	"vars":             "not a setting",
	"params":           "not a setting",
	"item_id":          "not a setting",
	"limit.key":        "not a setting",
	"limit.unreported": "not a setting",
}

// fieldKeys lists the key path of each yaml field of t, one level into a struct that is a
// section of the file (trigger, gate, limit).
func fieldKeys(t reflect.Type, prefix string, deep map[string]bool) []string {
	var out []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		name := strings.Split(f.Tag.Get("yaml"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		key := prefix + name
		ft := f.Type
		if ft.Kind() == reflect.Ptr {
			ft = ft.Elem()
		}
		if deep[key] && ft.Kind() == reflect.Struct {
			out = append(out, fieldKeys(ft, key+".", nil)...)
			continue
		}
		out = append(out, key)
	}
	return out
}

// FieldKeys returns the key paths of the job and the config types. The drift test uses it.
func FieldKeys(l Level) []string {
	if l == LevelGlobal {
		return fieldKeys(reflect.TypeOf(config.Config{}), "", nil)
	}
	if l == LevelLifecycle {
		return fieldKeys(reflect.TypeOf(job.Lifecycle{}), "", map[string]bool{"limit": true})
	}
	return fieldKeys(reflect.TypeOf(job.Job{}), "", map[string]bool{"trigger": true, "gate": true, "limit": true})
}

// Value is a parsed input.
type Value struct {
	Scalar Scalar
	// Clear means remove the key.
	Clear bool
	// List holds the entries of a KindList row, in order.
	List []string
	// Lists holds the lists of a KindPolicy row that changed, by name. A list with no entry is
	// removed from the file.
	Lists map[string][]string
	// Servers holds the servers that a KindServers row wants, in order.
	Servers []Server
}

// Server is one MCP server of the servers form. Env is not an input of the form: the store
// keeps the Env of a server whose line did not change.
type Server struct {
	Name    string
	Command string
	Args    []string
	Env     map[string]string
}

// Line returns the text of a server in the form: name command arg…
func (s Server) Line() string {
	return strings.Join(append([]string{s.Name, s.Command}, s.Args...), " ")
}

// ParseServer reads a line of the servers form: name command arg…, split on spaces.
func ParseServer(line string) (Server, error) {
	f := strings.Fields(line)
	if len(f) == 0 {
		return Server{}, errors.New("type name command arg…")
	}
	if len(f) < 2 {
		return Server{}, fmt.Errorf("mcp_servers.%s needs command: type name command arg…", f[0])
	}
	return Server{Name: f[0], Command: f[1], Args: f[2:]}, nil
}

// ParseList checks the entries of a KindList form. An empty entry is dropped.
func ParseList(entries []string) ([]string, error) {
	var out []string
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if e == "" {
			continue
		}
		for _, c := range e {
			if unicode.IsControl(c) {
				return nil, errors.New("type one line of text for each entry")
			}
		}
		out = append(out, e)
	}
	return out, nil
}

// Parse checks the text that a person typed for a row. It returns the value to write, or
// the message to show under the input.
func Parse(r Row, in string) (Value, error) {
	in = strings.TrimSpace(in)
	for _, c := range in {
		if unicode.IsControl(c) {
			return Value{}, errors.New("type one line of text")
		}
	}
	switch r.Kind {
	case KindInt:
		if r.ZeroIsNone && strings.EqualFold(in, "none") {
			return Value{Scalar: IntScalar(0)}, nil
		}
		n, err := strconv.Atoi(in)
		if err != nil || n < r.Min || n > 1_000_000 {
			if r.Min <= 0 {
				return Value{}, errors.New("type a whole number, 0 or more, such as 3")
			}
			return Value{}, fmt.Errorf("type a whole number, %d or more, such as %d", r.Min, r.Min+3)
		}
		return Value{Scalar: IntScalar(n)}, nil
	case KindDollars:
		if r.ClearIsNone && (strings.EqualFold(in, "none") || in == "") {
			return Value{Clear: true}, nil
		}
		f, err := strconv.ParseFloat(strings.TrimPrefix(in, "$"), 64)
		if err != nil || !(f > 0) || f > 1e9 {
			return Value{}, errors.New("type a dollar amount above 0, such as 10")
		}
		s, err := FloatScalar(f)
		if err != nil {
			return Value{}, errors.New("type a dollar amount above 0, such as 10")
		}
		return Value{Scalar: s}, nil
	case KindDuration:
		if r.ClearIsNone && (strings.EqualFold(in, "none") || in == "") {
			return Value{Clear: true}, nil
		}
		d, err := job.ParseDuration(in)
		if err != nil || d <= 0 || !durationText(in) {
			return Value{}, errors.New("type a time, such as 30m, 2h, or 7d")
		}
		s, _ := StringScalar(in)
		return Value{Scalar: s}, nil
	case KindModel:
		if in == "" {
			return Value{}, errors.New("type a model name, such as sonnet")
		}
		if err := job.CheckModelName(in); err != nil {
			return Value{}, errors.New("type a model name: letters, digits, and . - _ : [ ], with no - at the start")
		}
		s, err := StringScalar(in)
		if err != nil {
			return Value{}, err
		}
		return Value{Scalar: s}, nil
	case KindCron:
		if in == "" {
			return Value{}, errors.New("type a cron expression, such as 0 9 * * 1-5")
		}
		if _, err := job.ParseCron(in); err != nil {
			return Value{}, errors.New("type a cron expression, such as 0 9 * * 1-5")
		}
		if err := job.CheckCron(in); err != nil {
			return Value{}, err
		}
		s, err := StringScalar(in)
		if err != nil {
			return Value{}, err
		}
		return Value{Scalar: s}, nil
	case KindPriority:
		for _, p := range job.Priorities {
			if in == p {
				s, _ := StringScalar(in)
				return Value{Scalar: s}, nil
			}
		}
		return Value{}, errors.New("type one of " + strings.Join(job.Priorities, ", "))
	case KindChoice:
		for _, p := range PermissionModes {
			if in == p {
				s, _ := StringScalar(in)
				return Value{Scalar: s}, nil
			}
		}
		if in == "bypassPermissions" {
			return Value{}, errors.New("permission bypassPermissions is refused")
		}
		return Value{}, errors.New("type one of " + strings.Join(PermissionModes, ", "))
	case KindPath:
		if in == "" {
			return Value{Clear: true}, nil
		}
		if !strings.HasPrefix(in, "/") && !strings.HasPrefix(in, "~/") {
			return Value{}, errors.New("type a folder that starts with / or ~/")
		}
		for _, part := range strings.Split(in, "/") {
			if part == ".." {
				return Value{}, errors.New("type a folder with no .. in it")
			}
		}
		dir := in
		if strings.HasPrefix(in, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return Value{}, errors.New("cue cannot find your home folder")
			}
			dir = filepath.Join(home, in[2:])
		}
		fi, err := os.Stat(dir)
		if err != nil {
			return Value{}, errors.New("the folder does not exist")
		}
		if !fi.IsDir() {
			return Value{}, errors.New("that is a file: type a folder")
		}
		s, err := StringScalar(in)
		if err != nil {
			return Value{}, err
		}
		return Value{Scalar: s}, nil
	case KindPolicy, KindList, KindServers:
		return Value{}, errors.New("this row has a form with one entry for each line")
	}
	if in == "" {
		return Value{}, errors.New("type a value")
	}
	s, err := StringScalar(in)
	if err != nil {
		return Value{}, err
	}
	return Value{Scalar: s}, nil
}

// durationText accepts "30m", "2h", "7d", and the other plain Go forms, and nothing with a
// stray character.
func durationText(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c == '.' || c >= 'a' && c <= 'z' || c == 'µ') {
			return false
		}
	}
	return true
}

// FormatDollars shows 5 as $5 and 2.5 as $2.50.
func FormatDollars(f float64) string {
	if f == float64(int64(f)) {
		return "$" + strconv.FormatInt(int64(f), 10)
	}
	return "$" + strconv.FormatFloat(f, 'f', 2, 64)
}

// FormatDuration shows 30m, 2h, and 7d.
func FormatDuration(d time.Duration) string {
	if d <= 0 {
		return "none"
	}
	if d%(24*time.Hour) == 0 {
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	}
	s := d.String() // such as 30m0s, 1h0m0s, 1h30m0s, or 45s
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

func dollars(f float64) string {
	if f <= 0 {
		return "none"
	}
	return FormatDollars(f)
}

func count(n int, zeroIsNone bool) string {
	if n == 0 && zeroIsNone {
		return "none"
	}
	return strconv.Itoa(n)
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// JobValues returns the displayed value of each job row for a loaded job.
func JobValues(j *job.Job) map[string]string {
	v := map[string]string{
		"model":              orDefault(j.Model),
		"limit.daily_cost":   dollars(j.Limit.DailyCost),
		"limit.max_cost":     dollars(j.Limit.MaxCost),
		"limit.max_runs":     strconv.Itoa(j.Limit.MaxRuns),
		"limit.max_items":    strconv.Itoa(j.Limit.MaxItems),
		"limit.max_attempts": strconv.Itoa(j.Limit.MaxAttempts),
		"limit.max_requeues": strconv.Itoa(j.Limit.MaxRequeues),
		"limit.max_queue":    strconv.Itoa(j.Limit.MaxQueue),
		"limit.timeout":      FormatDuration(j.Limit.Timeout.D()),
		"limit.waiting_ttl":  FormatDuration(j.Limit.WaitingTTL.D()),
		"limit.priority":     j.Limit.Priority,
		"trigger.every":      FormatDuration(j.Trigger.Every.D()),
		"trigger.cron":       orNone(j.Trigger.Cron),
		"gate.model":         "none",
		"permission":         orDefault2(j.Permission, "auto"),
		"policy":             plural(policyCount(j), "entry", "entries"),
		"cwd":                orNone(j.Cwd),
		"gate.env":           "none",
		"mcp_servers":        plural(len(j.MCPServers), "server", "servers"),
	}
	if j.Gate != nil {
		v["gate.model"] = orNone(j.Gate.Model)
		v["gate.env"] = plural(len(j.Gate.Env), "name", "names")
	}
	return v
}

func orDefault2(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// plural shows a count with its unit: none, 1 server, 3 servers.
func plural(n int, one, many string) string {
	switch n {
	case 0:
		return "none"
	case 1:
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// policyCount is the number of entries in the policy lists of a job, egress rules included.
func policyCount(j *job.Job) int {
	p := j.Policy
	return len(p.Read) + len(p.Write) + len(p.Commands) + len(p.Skills) + len(p.Agents) + len(p.MCP) +
		len(p.Repos) + len(p.Egress) + len(p.Web) + len(p.Hosts) + len(p.Env)
}

// PolicyList returns one list of a policy by its name in PolicyGroup.
func PolicyList(p job.Policy, name string) []string {
	switch name {
	case "read":
		return p.Read
	case "write":
		return p.Write
	case "commands":
		return p.Commands
	case "skills":
		return p.Skills
	case "agents":
		return p.Agents
	case "mcp":
		return p.MCP
	case "repos":
		return p.Repos
	case "web":
		return p.Web
	case "hosts":
		return p.Hosts
	case "env":
		return p.Env
	}
	return nil
}

// ServerLines returns the servers of a job as the lines of the servers form, by name.
func ServerLines(m map[string]job.MCPServer) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []string
	for _, n := range names {
		out = append(out, Server{Name: n, Command: m[n].Command, Args: m[n].Args}.Line())
	}
	return out
}

// LogKeys returns the keys of JobLogValues in the order that the log shows them.
func LogKeys() []string {
	keys := []string{"permission"}
	for _, g := range PolicyGroup {
		keys = append(keys, "policy."+g)
	}
	return append(keys, "cwd", "gate.env", "mcp_servers")
}

func serverLogLines(m map[string]job.MCPServer) []string {
	names := make([]string, 0, len(m))
	for n := range m {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []string
	for _, n := range names {
		line := n + " " + m[n].Command
		if len(m[n].Args) > 0 {
			sum := sha256.Sum256([]byte(strings.Join(m[n].Args, "\x00")))
			line += " args:" + hex.EncodeToString(sum[:3])
		}
		out = append(out, line)
	}
	return out
}

// JobLogValues returns the full text of each entry of the five widening rows, by log key: the
// permission, the cwd, each policy list as policy.<list>, gate.env, and mcp_servers. The daemon
// compares two of these and logs +entry and −entry. A secret shows by name.
//
// A server shows by name and command. Its arguments may hold a token, so the log shows a short
// fingerprint of them, and never its env.
func JobLogValues(j *job.Job) map[string][]string {
	v := map[string][]string{
		"permission":  {j.Permission},
		"cwd":         nil,
		"gate.env":    nil,
		"mcp_servers": serverLogLines(j.MCPServers),
	}
	if j.Cwd != "" {
		v["cwd"] = []string{j.Cwd}
	}
	if j.Gate != nil {
		v["gate.env"] = j.Gate.Env
	}
	for _, g := range PolicyGroup {
		v["policy."+g] = PolicyList(j.Policy, g)
	}
	return v
}

func orDefault(s string) string {
	if s == "" {
		return "default"
	}
	return s
}

// GlobalValues returns the displayed value of each global row for a config.
func GlobalValues(c config.Config) map[string]string {
	return map[string]string{
		"max_runs":          strconv.Itoa(c.MaxRuns),
		"max_gates":         strconv.Itoa(c.MaxGates),
		"max_runs_per_hour": count(c.MaxRunsPerHour, true),
		"daily_cost":        dollars(c.DailyCost),
		"notify":            c.Notify,
		"keep_runs":         FormatDuration(c.KeepRuns.D()),
	}
}

// LifecycleValues returns the displayed value of each lifecycle row for a loaded lifecycle. A
// key that the lifecycle does not set shows the default of its row.
func LifecycleValues(l *job.Lifecycle) map[string]string {
	v := map[string]string{}
	for _, r := range RowsFor(LevelLifecycle) {
		v[r.Key] = r.Default
	}
	if l == nil {
		return v
	}
	if l.Model != "" {
		v["model"] = l.Model
	}
	if l.Cwd != "" {
		v["cwd"] = l.Cwd
	}
	lim := l.Limit
	if lim == nil {
		return v
	}
	setInt := func(key string, n int) {
		if n != 0 {
			v["limit."+key] = strconv.Itoa(n)
		}
	}
	setInt("max_runs", lim.MaxRuns)
	setInt("max_items", lim.MaxItems)
	setInt("max_attempts", lim.MaxAttempts)
	setInt("max_requeues", lim.MaxRequeues)
	setInt("max_queue", lim.MaxQueue)
	if lim.MaxCost > 0 {
		v["limit.max_cost"] = dollars(lim.MaxCost)
	}
	if lim.DailyCost > 0 {
		v["limit.daily_cost"] = dollars(lim.DailyCost)
	}
	if lim.Timeout > 0 {
		v["limit.timeout"] = FormatDuration(lim.Timeout.D())
	}
	if lim.WaitingTTL > 0 {
		v["limit.waiting_ttl"] = FormatDuration(lim.WaitingTTL.D())
	}
	if lim.Priority != "" {
		v["limit.priority"] = lim.Priority
	}
	return v
}

// LifecycleLimitValues returns the text of each limit key that a lifecycle sets, by the key
// under limit (such as daily_cost). It is empty when the lifecycle sets no limit.
func LifecycleLimitValues(lim *job.LifecycleLimit) map[string]string {
	if lim == nil {
		return nil
	}
	l := &job.Lifecycle{Limit: lim}
	all := LifecycleValues(l)
	out := map[string]string{}
	set := map[string]bool{
		"max_runs": lim.MaxRuns != 0, "max_items": lim.MaxItems != 0, "max_attempts": lim.MaxAttempts != 0,
		"max_requeues": lim.MaxRequeues != 0, "max_queue": lim.MaxQueue != 0, "waiting_ttl": lim.WaitingTTL != 0,
		"timeout": lim.Timeout != 0, "max_cost": lim.MaxCost != 0, "daily_cost": lim.DailyCost != 0, "priority": lim.Priority != "",
	}
	for k, on := range set {
		if on {
			out[k] = all["limit."+k]
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// modelRank orders the model families by cost: haiku, sonnet, opus. A name with none of the
// words has no rank, 0.
func modelRank(name string) int {
	n := strings.ToLower(name)
	switch {
	case strings.Contains(n, "opus"):
		return 3
	case strings.Contains(n, "sonnet"):
		return 2
	case strings.Contains(n, "haiku"):
		return 1
	}
	return 0
}

// RaisesCost reports whether a change of a lifecycle row from old to new can raise the cost of
// the jobs that get the value. Both are displayed values. A model change is a raise unless both
// names have a rank and the new rank is not above the old one. A count, a dollar amount, or a
// time is a raise when the new value is higher, or when a dollar row goes to none, which means
// no limit.
func RaisesCost(r Row, old, new string) bool {
	if !r.Cost || old == new {
		return false
	}
	if r.Kind == KindModel {
		a, b := modelRank(old), modelRank(new)
		return !(a > 0 && b > 0 && b <= a)
	}
	if r.Kind == KindDollars {
		if new == "none" {
			return old != "none"
		}
		if old == "none" {
			return false
		}
	}
	a, ok1 := numeric(r, old)
	b, ok2 := numeric(r, new)
	if !ok1 || !ok2 {
		return true
	}
	return b > a
}

// numeric reads a displayed value as a number for the comparison of RaisesCost.
func numeric(r Row, s string) (float64, bool) {
	switch r.Kind {
	case KindDuration:
		d, err := job.ParseDuration(s)
		return float64(d), err == nil
	case KindDollars:
		f, err := strconv.ParseFloat(strings.TrimPrefix(s, "$"), 64)
		return f, err == nil
	}
	f, err := strconv.ParseFloat(s, 64)
	return f, err == nil
}

// DisplayValue returns how a row shows a value that Parse gave. A clear shows the default.
func DisplayValue(r Row, v Value) string {
	if v.Clear {
		return r.Default
	}
	switch t := v.Scalar.any.(type) {
	case int:
		if t == 0 && r.ZeroIsNone {
			return "none"
		}
		if r.Kind == KindDollars {
			return FormatDollars(float64(t))
		}
		return strconv.Itoa(t)
	case float64:
		return FormatDollars(t)
	case string:
		return t
	}
	return v.Scalar.text
}

// LimitRaised reports whether a change of a dollar limit from old to new raised it: a higher
// amount, or a limit that became none, which means no limit. Both are displayed values.
func LimitRaised(old, new string) bool {
	if new == "none" {
		return old != "none"
	}
	if old == "none" {
		return false
	}
	a, err1 := strconv.ParseFloat(strings.TrimPrefix(old, "$"), 64)
	b, err2 := strconv.ParseFloat(strings.TrimPrefix(new, "$"), 64)
	return err1 == nil && err2 == nil && b > a
}

// Raises reports whether the global change from old to new widens a cap: a higher
// max_runs, max_runs_per_hour, or daily_cost, or a cap that becomes none.
func Raises(r Row, old, new string) bool {
	if !r.Cap {
		return false
	}
	if new == "none" {
		return old != "none"
	}
	if old == "none" {
		return false
	}
	a, err1 := strconv.ParseFloat(strings.TrimPrefix(old, "$"), 64)
	b, err2 := strconv.ParseFloat(strings.TrimPrefix(new, "$"), 64)
	if err1 != nil || err2 != nil {
		return false
	}
	return b > a
}
