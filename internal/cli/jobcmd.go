package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/card"
	"github.com/victorfrederiknielsen/cue/internal/gate"
	"github.com/victorfrederiknielsen/cue/internal/job"
	"github.com/victorfrederiknielsen/cue/internal/paths"
)

const jobRenderUsage = "usage: cue job render <file>.job.ts [--trust-source] [--replace]"

// cmdJob runs `cue job render`. It writes <name>.yaml beside <name>.job.ts. It replaces a
// <name>.yaml that a person wrote only with --replace.
func cmdJob(args []string) int {
	if len(args) == 0 || args[0] != "render" {
		fmt.Fprintln(os.Stderr, jobRenderUsage)
		return 2
	}
	opts := gate.RenderOptions{}
	var src string
	for _, a := range args[1:] {
		switch {
		case a == "--trust-source":
			opts.TrustSource = true
		case a == "--replace":
			opts.Replace = true
		case src == "" && !strings.HasPrefix(a, "-"):
			src = a
		default:
			fmt.Fprintln(os.Stderr, jobRenderUsage)
			return 2
		}
	}
	if src == "" {
		fmt.Fprintln(os.Stderr, jobRenderUsage)
		return 2
	}
	if !strings.HasSuffix(src, gate.SourceSuffix) {
		return fail(fmt.Errorf("a job source ends in %s", gate.SourceSuffix))
	}
	dest, err := gate.WriteJobFile(context.Background(), src, os.Environ(), opts)
	if err != nil {
		return fail(err)
	}
	b, _ := os.ReadFile(dest)
	fmt.Printf("wrote %s (%d sources)\n", dest, len(job.ParseHeader(b)))
	printRenderCard(dest, opts.TrustSource)
	return 0
}

// printRenderCard prints the card of the job file that a render wrote. It never fails the
// render. It runs the job's gate with --describe only for a source that the user trusts
// (--trust-source), because that runs the source file outside the render's permission grant.
func printRenderCard(dest string, trust bool) {
	name := strings.TrimSuffix(filepath.Base(dest), ".yaml")
	lc := job.LoadLifecycles(filepath.Dir(dest)).For(name)
	j, err := job.LoadFileIn(dest, lc)
	if err != nil {
		fmt.Printf("card: not built: %v\n", err)
		return
	}
	var st *job.Stage
	if lc != nil {
		for i := range lc.Stages {
			if lc.Stages[i].Job == name {
				st = &lc.Stages[i]
			}
		}
	}
	var decl *gate.CardDecl
	note := ""
	if j.Gate != nil && (j.Gate.File != "" || (len(j.Gate.Command) > 0 && j.Gate.Protocol == 2)) {
		if !trust {
			note = "the gate runs only with --trust-source"
		} else if t, err := gate.Describe(context.Background(), j, os.Environ()); err != nil {
			note = short(err.Error(), 200)
		} else {
			decl = t.Card
		}
	}
	c := card.Build(j, decl, st, lc)
	for _, l := range c.Lines(80, false) {
		fmt.Println(l)
	}
	if note != "" {
		fmt.Printf("card: gate not described: %s\n", note)
	}
}

// validateRender renders each job source again and compares the result with the job file.
// With no file it takes every *.job.ts in the jobs folder. It runs the source code, so it
// is for a source that you trust.
func validateRender(files []string) int {
	if len(files) == 0 {
		entries, _ := os.ReadDir(paths.JobsDir())
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), gate.SourceSuffix) {
				files = append(files, filepath.Join(paths.JobsDir(), e.Name()))
			}
		}
		sort.Strings(files)
	}
	if len(files) == 0 {
		fmt.Println("No job sources in " + paths.JobsDir())
		return 0
	}
	bad := 0
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), gate.SourceSuffix)
		fresh, err := gate.RenderFile(context.Background(), f, os.Environ(), gate.RenderOptions{})
		if err != nil {
			bad++
			fmt.Printf("✗ job:%s does not render\n    %s\n", name, err)
			continue
		}
		have, err := os.ReadFile(gate.JobFileOf(f))
		switch {
		case errors.Is(err, os.ErrNotExist):
			bad++
			fmt.Printf("✗ job:%s has no job file; run cue job render %s\n", name, f)
		case err != nil:
			bad++
			fmt.Printf("✗ job:%s: %v\n", name, err)
		case !bytes.Equal(have, fresh):
			bad++
			fmt.Printf("✗ job:%s differs from a fresh render; run cue job render %s\n", name, f)
		default:
			fmt.Printf("✓ job:%s matches its job source\n", name)
		}
	}
	if bad > 0 {
		return 1
	}
	return 0
}

// warnUnrendered prints a warning for each job source in the jobs folder that has no job file.
func warnUnrendered() {
	entries, _ := os.ReadDir(paths.JobsDir())
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), gate.SourceSuffix) {
			continue
		}
		if _, err := os.Stat(gate.JobFileOf(filepath.Join(paths.JobsDir(), e.Name()))); err != nil {
			fmt.Printf("! %s has no job file; run cue job render %s\n", e.Name(), filepath.Join(paths.JobsDir(), e.Name()))
		}
	}
}
