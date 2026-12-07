package initaudit

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func boardFindings() *Findings {
	sug := func(recipe, unit string) Record {
		return Record{Kind: "suggestion", Recipe: recipe, Unit: unit, Handoff: &Handoff{Recipes[recipe].From, Recipes[recipe].To}}
	}
	return &Findings{Records: []Record{
		{Kind: "unit", Unit: "app"},
		{Kind: "step", Unit: "app", Step: "deploy", State: "manual"},
		{Kind: "step", Unit: "repo", Step: "spec", State: "manual"},
		sug("migration-pending", "app"), sug("release-brief", "app"), sug("spec-gap", "app"), sug("test-gap", "app"),
	}}
}

func TestBoardStates(t *testing.T) {
	ch := Choices{}
	ch.Decline("release-brief:app", Recipes["release-brief"])
	ch["spec-gap:app"] = Choice{Decision: "declined", Recipe: 0} // an older version of the recipe
	ch["test-gap:app"] = Choice{Decision: "written", Files: map[string]string{filepath.Join(t.TempDir(), "gone.yaml"): "x"}}
	b := NewBoard(boardFindings(), ch, &Facts{})
	if !slices.Equal(b.Units, []string{"app", "repo"}) {
		t.Fatalf("units %v", b.Units)
	}
	if b.Cells["app"]["deploy"] != "manual" || b.Cells["repo"]["spec"] != "manual" {
		t.Errorf("cells %v", b.Cells)
	}
	want := map[string]string{"migration-pending:app": "new", "release-brief:app": "declined", "spec-gap:app": "new", "test-gap:app": "edited"}
	for _, r := range b.Rows {
		if r.State != want[r.Key] {
			t.Errorf("%s: state %s, want %s", r.Key, r.State, want[r.Key])
		}
		if r.Before != (r.Key == "spec-gap:app") {
			t.Errorf("%s: before %v", r.Key, r.Before)
		}
	}
	if b.Count("app") != 3 {
		t.Errorf("count %d: a declined row does not count", b.Count("app"))
	}
	if OnRow(RepoUnit, "deploy") || !OnRow(RepoUnit, "spec") || !OnRow("app", "deploy") {
		t.Error("OnRow")
	}
}

// TestBoardTracker shows the tracker rows by the tracker answer: they wait while the
// question is open, they are new after github, and untracked after none.
func TestBoardTracker(t *testing.T) {
	fs := &Findings{Records: []Record{
		{Kind: "suggestion", Recipe: "pr-link", Unit: RepoUnit, Handoff: &Handoff{"code", "merge"}},
		{Kind: "suggestion", Recipe: "spec-gap", Unit: "app", Handoff: &Handoff{"spec", "code"}},
	}}
	unseen := &Facts{Origin: &Origin{Host: "github.com", Repo: "vfn/app"}, Tracker: "unseen"}
	asked := &Facts{Origin: &Origin{Host: "github.com", Repo: "vfn/app"}, Tracker: "github"}
	state := func(b Board) string { return b.Rows[0].State + "," + b.Rows[1].State }

	b := NewBoard(fs, Choices{}, unseen)
	if state(b) != "waits,new" || !b.Ask || !slices.Equal(b.Waiting(), []string{"pr-link:repo"}) || b.Count(RepoUnit) != 1 {
		t.Errorf("unseen: %s, ask %v, waiting %v", state(b), b.Ask, b.Waiting())
	}
	if b := NewBoard(fs, Choices{}, asked); state(b) != "new,new" || b.Ask {
		t.Errorf("asked: %s", state(b))
	}
	ch := Choices{}
	if err := ch.AnswerTracker("jira"); err == nil {
		t.Error("the tracker is github or none")
	}
	ch.AnswerTracker("none")
	if b := NewBoard(fs, ch, unseen); state(b) != "untracked,new" || b.Ask || b.Count(RepoUnit) != 0 {
		t.Errorf("none: %s", state(b))
	}
	ch.AnswerTracker("github")
	if b := NewBoard(fs, ch, unseen); state(b) != "new,new" || b.Ask {
		t.Errorf("github: %s", state(b))
	}
	if b := NewBoard(fs, Choices{}, &Facts{}); state(b) != "untracked,new" || b.Ask {
		t.Errorf("no origin: %s", state(b))
	}
}

func TestRestoreKeepsTheFilesOfAnEarlierWrite(t *testing.T) {
	ch := Choices{}
	ch.Decline("a:x", Recipes["spec-gap"])
	ch.Restore("a:x")
	if _, ok := ch["a:x"]; ok {
		t.Error("a restored choice without files is gone")
	}
	ch["b:x"] = Choice{Decision: "written", Files: map[string]string{"/f": "s"}}
	ch.Decline("b:x", Recipes["spec-gap"])
	ch.Restore("b:x")
	if c := ch["b:x"]; c.Decision != "" || c.Files["/f"] != "s" {
		t.Errorf("restore lost the files: %+v", c)
	}
}

func TestForgetKeepsSharedAndEditedFiles(t *testing.T) {
	dir := t.TempDir()
	file := func(p, s string) (string, string) {
		p = filepath.Join(dir, p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o644)
		return p, FileSum(p)
	}
	gate, gs := file("spec-gap.gate.ts", "g")
	skill, ss := file(".claude/skills/cue-spec-gap/SKILL.md", "s")
	lib, ls := file("init-lib.ts", "l")
	kit, ks := file(".cue/gate.ts", "k")
	shared, shs := file("shared.ts", "x")
	edited, es := file("edited.ts", "e")
	os.WriteFile(edited, []byte("you changed it"), 0o644)
	ch := Choices{
		"spec-gap:app": {Decision: "written", Files: map[string]string{gate: gs, skill: ss, lib: ls, kit: ks, shared: shs, edited: es}},
		"spec-gap:web": {Decision: "written", Files: map[string]string{shared: shs}},
	}
	kept := ch.Forget("spec-gap:app")
	if !slices.Equal(kept, []string{edited}) {
		t.Errorf("kept %v", kept)
	}
	for p, gone := range map[string]bool{gate: true, skill: true, filepath.Dir(skill): true, lib: false, kit: false, shared: false, edited: false} {
		if _, err := os.Stat(p); os.IsNotExist(err) != gone {
			t.Errorf("%s: gone %v, want %v", p, !gone, gone)
		}
	}
	if _, ok := ch["spec-gap:app"]; ok {
		t.Error("the forgotten suggestion is still written")
	}
	if ch.Forget("spec-gap:none") != nil {
		t.Error("forget of an unknown key")
	}
}
