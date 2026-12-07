package store

import "testing"

// A run's title is its item's title, found through the reply that took the item over,
// and an attach's title is that of the run it opened.
func TestRunTitles(t *testing.T) {
	s := open(t)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.DB.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	run := func(id, kind, parent string, started int) {
		exec(`INSERT INTO runs(id,job,key,kind,status,parent,started) VALUES(?,?,?,?,?,?,?)`, id, "j", id, kind, RunDone, parent, started)
	}
	run("r1", KindRun, "", 1)     // asked, then a reply took its item over
	run("r2", KindReply, "r1", 2) // the reply holds the item now
	run("a3", KindAttach, "r1", 3)
	run("r4", KindRun, "", 4) // an item with a source and no title
	run("r5", KindRun, "", 5) // no item at all
	exec(`INSERT INTO items(id,job,source_id,key,title,status,run_id,created,updated) VALUES('i1','j','deploy:abc','k','QA deploy-6: 0009','done','r2',1,1)`)
	exec(`INSERT INTO items(id,job,source_id,key,title,status,run_id,created,updated) VALUES('i2','j','pr:acme/web#12','k','','done','r4',1,1)`)
	runs, err := s.Runs("", nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"r1": "QA deploy-6: 0009", "r2": "QA deploy-6: 0009", "a3": "QA deploy-6: 0009", "r4": "pr:acme/web#12", "r5": ""}
	for _, r := range runs {
		if r.Title != want[r.ID] {
			t.Errorf("run %s has title %q, want %q", r.ID, r.Title, want[r.ID])
		}
	}
}
