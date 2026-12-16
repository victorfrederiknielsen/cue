package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/config"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/gate/kit"
	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// cmdGate runs "cue gate init <file> [--force]".
func cmdGate(args []string) int {
	if len(args) == 0 || args[0] != "init" {
		fmt.Fprintln(os.Stderr, "usage: cue gate init <file>.ts [--force]")
		return 2
	}
	force := false
	var file string
	for _, a := range args[1:] {
		switch {
		case a == "--force":
			force = true
		case file == "":
			file = a
		default:
			fmt.Fprintln(os.Stderr, "usage: cue gate init <file>.ts [--force]")
			return 2
		}
	}
	if !strings.HasSuffix(file, ".ts") {
		return fail(errors.New("a gate file ends in .ts"))
	}
	wrote, err := gateInit(file, force)
	for _, w := range wrote {
		fmt.Println("wrote " + w)
	}
	if err != nil {
		return fail(err)
	}
	fmt.Printf("Next: write the gate, test it with node --test, and set gate: { file: %s } in the job.\n", filepath.Base(file))
	return 0
}

// gateInit writes the kit to <dir>/.cue/ and, when the gate file does not exist, a
// template. .cue/kit.sum records what it wrote, so a later init can see a hand edit.
func gateInit(file string, force bool) ([]string, error) {
	if fi, err := os.Stat(file); err == nil && !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file: give the path of a gate file", file)
	}
	wrote, err := gateKit(file, force)
	if err != nil {
		return wrote, err
	}
	if _, err := os.Stat(file); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(file, kit.Template(), 0o644); err != nil {
			return wrote, err
		}
		wrote = append(wrote, file)
	}
	return wrote, nil
}

// gateKit writes the kit to <dir>/.cue/ for a gate file, and no template. cue install calls
// it, because the install writes the gate itself.
func gateKit(file string, force bool) ([]string, error) {
	dir := filepath.Join(filepath.Dir(file), ".cue")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	sums := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(dir, "kit.sum")); err == nil {
		json.Unmarshal(b, &sums)
	}
	files := kit.Files()
	for name := range files {
		p := filepath.Join(dir, name)
		cur, err := os.ReadFile(p)
		if err != nil || force {
			continue
		}
		if want, ok := sums[name]; !ok || kit.Sum(cur) != want {
			return nil, fmt.Errorf("%s was changed by hand; keep your copy, or run cue gate init %s --force", p, file)
		}
	}
	var wrote []string
	next := map[string]string{}
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		b := files[name]
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return wrote, err
		}
		next[name] = kit.Sum(b)
		wrote = append(wrote, p)
	}
	b, _ := json.MarshalIndent(next, "", "  ")
	if err := os.WriteFile(filepath.Join(dir, "kit.sum"), append(b, '\n'), 0o644); err != nil {
		return wrote, err
	}
	return wrote, nil
}

// cliEnv is the environment that the daemon gives gates: this one, with config.path as PATH.
func cliEnv() []string {
	env := os.Environ()
	cfg := config.Load()
	if cfg.Path == "" {
		return env
	}
	out := []string{}
	for _, kv := range env {
		if !strings.HasPrefix(kv, "PATH=") {
			out = append(out, kv)
		}
	}
	return append(out, "PATH="+cfg.Path)
}

// printGate2 prints what cue validate says about a protocol 2 gate, or the reason it
// cannot run.
func printGate2(j *job.Job) error {
	t, err := gate.Describe(context.Background(), j, cliEnv())
	if err != nil {
		return err
	}
	where := strings.Join(j.Gate.Command, " ")
	if j.Gate.File != "" {
		node, version, _ := gate.FindNode(cliEnv())
		where = fmt.Sprintf("%s · kit %d · node %s at %s", gate.GateFile(j), t.Kit, version, node)
	}
	fmt.Printf("    gate      protocol 2 · %s\n", where)
	secrets := "no secrets"
	if len(j.Gate.Env) > 0 {
		secrets = "secrets " + strings.Join(j.Gate.Env, ", ")
	}
	fmt.Printf("    hooks     %s · outside the sandbox, with your file rights · %s\n", strings.Join(t.Hooks, ", "), secrets)
	if len(j.Gate.Hosts) > 0 {
		fmt.Printf("    sends to  %s (declared, not enforced)\n", strings.Join(j.Gate.Hosts, ", "))
	}
	fmt.Printf("    types     data %s · types %s\n", typeFields(t.Data), t.Hash)
	return nil
}

// fieldNames lists the top fields of a type, or its variants.
func typeFields(s *gate.Schema) string {
	if len(s.OneOf) > 0 {
		var vs []string
		for _, v := range s.OneOf {
			for _, p := range v.Props {
				if p.Schema.Const != nil {
					vs = append(vs, *p.Schema.Const+" "+typeFields(v))
				}
			}
		}
		return strings.Join(vs, " | ")
	}
	var names []string
	for _, p := range s.Props {
		if p.Schema.Const == nil {
			names = append(names, p.Name)
		}
	}
	return "{" + strings.Join(names, ", ") + "}"
}

// printGateCheck reads a protocol 2 gate's types before cue validate calls the job valid.
func printGateCheck(name string, j *job.Job) error {
	t, err := gate.Describe(context.Background(), j, cliEnv())
	if err == nil {
		err = gate.CheckVars(j, t)
	}
	if err != nil {
		fmt.Printf("✗ job:%s is invalid\n    %s\n", name, err)
		return err
	}
	return nil
}

// gateWriteProblems returns a problem for each gate file of a job (gate.ProtectedFiles)
// that policy.write covers. The guard and the sandbox refuse the write, but the policy
// asks for it, so the job is invalid.
func gateWriteProblems(j *job.Job) []string {
	home, _ := os.UserHomeDir()
	var p []string
	for _, f := range gate.ProtectedFiles(j) {
		if g := guard.PolicyWrites(j.Policy, j.Cwd, home, f); g != "" {
			p = append(p, fmt.Sprintf("policy.write %q covers %s, which the daemon runs outside the sandbox; narrow policy.write", g, f))
		}
	}
	return p
}

// doctorGate checks a protocol 2 gate: its runtime, its kit, and its types.
func doctorGate(j *job.Job) (bool, string, string) {
	what := "gate:" + j.Name
	t, err := gate.Describe(context.Background(), j, cliEnv())
	if err != nil {
		return false, what, err.Error()
	}
	detail := fmt.Sprintf("protocol 2 · hooks %s · types %s", strings.Join(t.Hooks, ", "), t.Hash)
	if j.Gate.File != "" {
		node, version, _ := gate.FindNode(cliEnv())
		detail = fmt.Sprintf("kit %d · node %s at %s · ", t.Kit, version, node) + detail
		if t.Kit < kit.Version {
			detail += fmt.Sprintf(" · kit %d is available: cue gate init %s", kit.Version, gate.GateFile(j))
		}
	}
	return true, what, detail
}

// validateGate is cue validate job:<name> --gate <file>: it reads the types of the gate
// in file, as it would run for the job, and, when the daemon answers, lists the open
// items and the cursor that do not fit them. It runs no hook and changes nothing.
func validateGate(name, file string) int {
	j, err := job.LoadNamed(paths.JobsDir(), name)
	if err != nil {
		return fail(err)
	}
	abs, _ := filepath.Abs(file)
	next := *j.Gate
	next.File, next.Command, next.Protocol, next.Model = abs, nil, 0, ""
	if next.Runtime == "" {
		next.Runtime = "node"
	}
	j.Gate = &next
	j.Name = name + "--gate-preview"
	gate.ForgetTypes(j.Name)
	t, err := gate.Describe(context.Background(), j, cliEnv())
	if err != nil {
		fmt.Printf("✗ %s does not describe its types\n    %s\n", file, err)
		return 1
	}
	fmt.Printf("✓ %s: kit %d · hooks %s · types %s\n", file, t.Kit, strings.Join(t.Hooks, ", "), t.Hash)
	fmt.Printf("    data      %s\n", typeFields(t.Data))
	c, err := client.New()
	var items []store.Item
	if err == nil {
		err = c.Get("/items?job="+name+"&limit=1000", &items)
	}
	if err != nil {
		fmt.Println("    open      the daemon does not answer, so cue cannot check the open items")
		return 0
	}
	fit, stale := 0, 0
	for _, it := range items {
		if store.Terminal(it.Status) {
			continue
		}
		if err := t.Data.Validate(it.Data, "data"); err != nil {
			stale++
			fmt.Printf("    stale     item:%s %s · %v\n", it.ID, it.SourceID, err)
			continue
		}
		fit++
	}
	fmt.Printf("    open      %s the new types; %s the gate as stale\n", count(fit, "item fits", "items fit"), count(stale, "reaches", "reach"))
	if t.Has("prepare") {
		fmt.Println("    prepare   ready items that fit prepare before their next run")
	}
	var cur struct {
		Cursor json.RawMessage `json:"cursor"`
	}
	if c.Get("/jobs/"+name+"/cursor", &cur) == nil && len(cur.Cursor) > 0 && string(cur.Cursor) != "null" {
		if err := t.Cursor.Validate(cur.Cursor, "cursor"); err != nil {
			if t.Migrate {
				fmt.Printf("    cursor    does not fit (%v); the gate's migrate gets it\n", err)
			} else {
				fmt.Printf("    cursor    does not fit (%v), and the gate has no migrate: the first check fails\n", err)
			}
		} else {
			fmt.Println("    cursor    fits the new types")
		}
	}
	fmt.Println("    next      cue pause job:" + name + ", change gate:, then cue resume job:" + name)
	return 0
}

// count writes n with the singular or the plural words.
func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
