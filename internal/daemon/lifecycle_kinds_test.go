package daemon

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/gate"
)

const describeKinds = `{"version":2,"kit":4,"hooks":["check"],"hash":"k1",
 "types":{"vars":{"type":"object","properties":{},"additionalProperties":false},"cursor":{"type":"null"},
  "data":{"oneOf":[
   {"type":"object","description":"a first thing","properties":{"kind":{"type":"string","const":"one"}},"required":["kind"],"additionalProperties":false},
   {"type":"object","description":"a second thing","properties":{"kind":{"type":"string","const":"two"}},"required":["kind"],"additionalProperties":false}]}}}`

// GET /lifecycles sets the kinds of a stage after the daemon read the types of its gate, sets none
// before the first read, and sets none for a lifecycle with a handover problem.
func TestLifecyclesRouteSetsKinds(t *testing.T) {
	f := newLCFixture(t)
	script := filepath.Join(f.cwd, "gate")
	if err := os.WriteFile(script, []byte("#!/bin/sh\ncat <<'EOF'\n"+describeKinds+"\nEOF\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	f.put("a.yaml", strings.Replace(lcJobBody, "gate: {file: g.ts}", "gate: {command: ["+script+"], protocol: 2}", 1))
	f.put("flow.lifecycle.yaml", f.lifecycle("acme/x", ""))
	f.d.reloadJobs()
	gate.ForgetTypes("a")
	t.Cleanup(func() { gate.ForgetTypes("a") })

	stage := func(i int) StageView {
		t.Helper()
		var lcs []LifecycleView
		getAPI(t, f.d, "/lifecycles", &lcs)
		if len(lcs) != 1 || len(lcs[0].Stages) != 2 {
			t.Fatalf("lifecycles = %+v", lcs)
		}
		return lcs[0].Stages[i]
	}

	// Before the first check no job has cached types, so no stage has kinds.
	if k := stage(0).Kinds; len(k) != 0 {
		t.Errorf("kinds before the first check = %+v", k)
	}

	// A check reads the types. Stage 1 gets the kinds. Stage 2 (job b, a gate with a file and no
	// cached types) gets none.
	j, ok := f.d.Job("a")
	if !ok {
		t.Fatal("job a is not loaded")
	}
	if _, err := gate.Describe(context.Background(), j, []string{"PATH=/usr/bin:/bin"}); err != nil {
		t.Fatal(err)
	}
	want := []KindView{{Name: "one", Doc: "a first thing"}, {Name: "two", Doc: "a second thing"}}
	got := stage(0).Kinds
	if len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("kinds after the check = %+v, want %+v", got, want)
	}
	if k := stage(1).Kinds; len(k) != 0 {
		t.Errorf("stage 2 has kinds %+v", k)
	}

	// A handover problem leaves out the flow, and the kinds with it.
	f.put("flow.lifecycle.yaml", strings.Replace(f.lifecycle("acme/x", ""), "then: [b]", "then: [zzzzzz]", 1))
	f.d.reloadJobs()
	var lcs []LifecycleView
	getAPI(t, f.d, "/lifecycles", &lcs)
	if len(lcs) != 1 || len(lcs[0].Problems) == 0 {
		t.Fatalf("lifecycles = %+v", lcs)
	}
	for _, s := range lcs[0].Stages {
		if len(s.Kinds) != 0 || len(s.Then) != 0 || s.Approve != "" {
			t.Errorf("stage %+v keeps a flow that is wrong", s)
		}
	}
}
