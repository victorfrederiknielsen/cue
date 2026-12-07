package job

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Webhook makes a job start from an HTTP request to the daemon's webhook listener.
type Webhook struct {
	// Secret names the secret that signs or authorizes each request.
	Secret string `yaml:"secret" json:"secret"`
	// Signature is how cue checks the request: github, hmac, or token.
	Signature string `yaml:"signature" json:"signature"`
	// Events lists the event names that the job takes. Empty means every event.
	Events []string `yaml:"events" json:"events,omitempty"`
	// Repo is the owner/name of the repository that the job works on. A delivery for another
	// repository does not reach the job. Empty means every repository.
	Repo string `yaml:"repo" json:"repo,omitempty"`
	// When maps a dotted payload path to the values it may have. Every path must match.
	When map[string][]Scalar `yaml:"when" json:"when,omitempty"`
	// Params maps a param to the dotted payload path that gives its value. Only a job
	// without a gate has them.
	Params map[string]string `yaml:"params" json:"params,omitempty"`
}

var repoPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)

// ValidRepo checks that s is owner/name: ASCII letters, digits, and _ . - in each part,
// and neither part is . or ..
func ValidRepo(s string) error {
	owner, name, _ := strings.Cut(s, "/")
	if !repoPattern.MatchString(s) || owner == "." || owner == ".." || name == "." || name == ".." {
		return fmt.Errorf("repo %q is not owner/name", s)
	}
	return nil
}

// RepoKey returns s in ASCII lower case, the form that every repository compare uses. It
// returns false when s has a byte over 0x7f or fails ValidRepo. It does not fold Unicode, so
// the Kelvin sign does not equal k.
func RepoKey(s string) (string, bool) {
	for i := 0; i < len(s); i++ {
		if s[i] > 0x7f {
			return "", false
		}
	}
	if ValidRepo(s) != nil {
		return "", false
	}
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + ('a' - 'A')
		}
	}
	return string(b), true
}

// SameRepo reports whether two repository names have the same RepoKey. A name that has no
// key matches nothing.
func SameRepo(a, b string) bool {
	ka, ok := RepoKey(a)
	if !ok {
		return false
	}
	kb, ok := RepoKey(b)
	return ok && ka == kb
}

// ValidRepoPattern checks that s is owner/name or owner/*. The * stands for every
// repository of the owner. No other wildcard is valid.
func ValidRepoPattern(s string) error {
	if owner, ok := strings.CutSuffix(s, "/*"); ok {
		if ValidRepo(owner+"/x") != nil {
			return fmt.Errorf("repo %q is not owner/name or owner/*", s)
		}
		return nil
	}
	if ValidRepo(s) != nil {
		return fmt.Errorf("repo %q is not owner/name or owner/*", s)
	}
	return nil
}

// RepoMatch reports whether the repository name matches pattern. A pattern owner/* matches
// every repository of the owner; any other pattern matches as SameRepo does. A name that has
// no RepoKey matches nothing, so owner/* never matches owner/. or owner/..
func RepoMatch(pattern, name string) bool {
	owner, wild := strings.CutSuffix(pattern, "/*")
	if !wild {
		return SameRepo(pattern, name)
	}
	if ValidRepoPattern(pattern) != nil {
		return false
	}
	kn, ok := RepoKey(name)
	if !ok {
		return false
	}
	ko, _ := RepoKey(owner + "/x")
	return strings.HasPrefix(kn, strings.TrimSuffix(ko, "x"))
}

// Signature modes.
const (
	SignatureGitHub = "github"
	SignatureHMAC   = "hmac"
	SignatureToken  = "token"
)

// Scalar is a YAML scalar kept as its text, so that `false` and `12` compare with the
// payload's values as text.
type Scalar string

func (s *Scalar) UnmarshalYAML(n *yaml.Node) error {
	if n.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: a when value must be a string, number, or boolean", n.Line)
	}
	*s = Scalar(n.Value)
	return nil
}

func (j *Job) validateWebhook() []string {
	w := j.Trigger.Webhook
	if w == nil {
		return nil
	}
	var p []string
	if w.Secret == "" {
		p = append(p, "trigger.webhook.secret is required: every webhook request must be signed or carry a token")
	}
	switch w.Signature {
	case SignatureGitHub, SignatureHMAC, SignatureToken:
	case "":
		p = append(p, "trigger.webhook.signature is required: github, hmac, or token")
	default:
		p = append(p, fmt.Sprintf("trigger.webhook.signature must be github, hmac, or token, not %q", w.Signature))
	}
	if w.Repo != "" {
		if err := ValidRepoPattern(w.Repo); err != nil {
			p = append(p, "trigger.webhook."+err.Error())
		}
	}
	for path := range w.When {
		if !validPath(path) {
			p = append(p, fmt.Sprintf("trigger.webhook.when: %q is not a dotted path", path))
		}
		if len(w.When[path]) == 0 {
			p = append(p, fmt.Sprintf("trigger.webhook.when.%s needs at least one value", path))
		}
	}
	if len(w.Params) > 0 && j.Gate != nil {
		p = append(p, "trigger.webhook.params is for a job without a gate; a gate reads the payload from trigger.events")
	}
	for name, path := range w.Params {
		pr, ok := j.Params[name]
		if !ok {
			p = append(p, fmt.Sprintf("trigger.webhook.params.%s is not a declared param", name))
			continue
		}
		if pr.Pattern == "" {
			p = append(p, fmt.Sprintf("params.%s needs a pattern: its value comes from a webhook payload", name))
		}
		if !validPath(path) {
			p = append(p, fmt.Sprintf("trigger.webhook.params.%s: %q is not a dotted path", name, path))
		}
	}
	if j.Gate == nil {
		for name, pr := range j.Params {
			if _, ok := w.Params[name]; pr.Required && !ok {
				p = append(p, fmt.Sprintf("params.%s is required, so trigger.webhook.params needs a path for it", name))
			}
		}
	}
	return p
}

func validPath(p string) bool {
	if p == "" {
		return false
	}
	for _, part := range strings.Split(p, ".") {
		if part == "" {
			return false
		}
	}
	return true
}

// Warnings returns what is allowed but worth a second look.
func (j *Job) Warnings() []string {
	var w []string
	if j.Trigger.Webhook != nil && len(j.Policy.Egress) > 0 {
		w = append(w, "trigger.webhook passes untrusted payloads to a job that may send data off this machine (policy.egress)")
	}
	if j.Limit.Unreported == "done" {
		w = append(w, "unreported: done marks unreported items done when a run ends")
	}
	if j.revisionsFromVar {
		w = append(w, "vars.max_revisions is deprecated; use limit.max_revisions")
	}
	if j.Gate != nil && len(j.Gate.Env) > 0 && len(j.Gate.Hosts) == 0 {
		w = append(w, "gate.env names secrets but gate.hosts lists no host that the gate sends to (declared, not enforced)")
	}
	if j.Harness == "claude-code" {
		w = append(w, ProjectSettingsWarnings(j.Cwd)...)
		home, _ := os.UserHomeDir()
		w = append(w, UserOnlyNameWarnings(home, j.Cwd, j.Policy.Skills, j.Policy.Agents)...)
		if _, err := j.ResolvePlugins(home); err != nil {
			w = append(w, err.Error()+"; runs of this job fail until it is fixed")
		}
	}
	return w
}

// RepoWarnings returns the warnings about the repository of a job. entryRepos holds the
// repository of each valid forward entry.
func (j *Job) RepoWarnings(entryRepos []string) []string {
	w := j.Trigger.Webhook
	if w == nil || w.Repo == "" {
		return nil
	}
	var out []string
	if len(entryRepos) > 0 {
		found := false
		for _, e := range entryRepos {
			found = found || RepoMatch(w.Repo, e)
		}
		if !found {
			out = append(out, fmt.Sprintf("trigger.webhook.repo %s is in no webhooks.forward entry", w.Repo))
		}
	}
	if v := j.Vars["repo"]; v != "" {
		if v != w.Repo && !RepoMatch(w.Repo, v) {
			out = append(out, fmt.Sprintf("vars.repo %s does not match trigger.webhook.repo %s", v, w.Repo))
		}
	}
	return out
}

// Lookup finds a dotted path in a decoded JSON value. A number part indexes an array.
func Lookup(v any, path string) (any, bool) {
	for _, part := range strings.Split(path, ".") {
		switch x := v.(type) {
		case map[string]any:
			next, ok := x[part]
			if !ok {
				return nil, false
			}
			v = next
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(x) {
				return nil, false
			}
			v = x[i]
		default:
			return nil, false
		}
	}
	return v, true
}

// ScalarText returns the text of a JSON scalar, and false for an object or array.
func ScalarText(v any) (string, bool) {
	switch x := v.(type) {
	case nil:
		return "null", true
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case json.Number:
		return x.String(), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	}
	return "", false
}

// Match reports whether an event and a payload pass the webhook's filters. When they do
// not, it says why.
func (w *Webhook) Match(event string, payload any) (bool, string) {
	if len(w.Events) > 0 {
		ok := false
		for _, e := range w.Events {
			if e == event {
				ok = true
				break
			}
		}
		if !ok {
			if event == "" {
				return false, "the request names no event"
			}
			return false, fmt.Sprintf("event %s is not in events", event)
		}
	}
	paths := make([]string, 0, len(w.When))
	for p := range w.When {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		v, ok := Lookup(payload, p)
		if !ok {
			return false, p + " is missing"
		}
		text, ok := ScalarText(v)
		if !ok {
			return false, p + " is not a single value"
		}
		match := false
		for _, want := range w.When[p] {
			if string(want) == text {
				match = true
				break
			}
		}
		if !match {
			return false, fmt.Sprintf("%s is %s", p, text)
		}
	}
	return true, ""
}

// ParamsFrom reads the webhook's params out of a payload.
func (w *Webhook) ParamsFrom(payload any) (map[string]string, error) {
	out := map[string]string{}
	for name, path := range w.Params {
		v, ok := Lookup(payload, path)
		if !ok {
			continue
		}
		text, ok := ScalarText(v)
		if !ok {
			return nil, fmt.Errorf("param %s: %s is not a single value", name, path)
		}
		if v == nil {
			continue
		}
		out[name] = text
	}
	return out, nil
}
