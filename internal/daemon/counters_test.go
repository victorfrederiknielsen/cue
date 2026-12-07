package daemon

import (
	"reflect"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// raise stores a new item of the job with a count, as a check commit does.
func raise(t *testing.T, d *Daemon, job, id, scope, name string, limits map[string]int) {
	t.Helper()
	_, v, _, _ := d.Store.CursorState(job)
	item := store.GateItem{ID: id, Title: id, Count: []store.CounterRef{{Scope: scope, Name: name}}}
	if _, err := d.Store.CommitGate2(job, v, store.CommitOptions{KeepCursor: true, Types: "h1", Limits: limits}, []store.GateItem{item}, nil, "k", 0); err != nil {
		t.Fatal(err)
	}
}

// A forged journal entry cannot change a counter: no report verb reaches the counters table.
func TestAForgedJournalEntryChangesNoCounter(t *testing.T) {
	d, j, _ := progressDaemon(t, describeProgress)
	it := startRun(t, d, j)
	raise(t, d, j.Name, "c", "CUE-1#5", "fixes", nil)
	before, _ := d.Store.Counters(j.Name)
	if before["CUE-1#5"]["fixes"] != 1 {
		t.Fatalf("counters = %v", before)
	}
	r, _ := d.Store.Run("r1")
	for i, e := range []protocol.Entry{
		{Verb: "counter", Item: it.ID, Text: "fixes 0"},
		{Verb: "counter", Item: it.ID, Text: "set"},
		{Verb: "reset", Item: it.ID, Text: "CUE-1#5"},
		{Verb: "counter", Item: "", Text: "CUE-1#5 fixes 0"},
		{Verb: "counters", Item: it.ID, Text: "0"},
	} {
		e.Seq, e.Type = int64(i+1), protocol.EReport
		if err := d.apply(r, e); err != nil {
			t.Fatalf("%s: %v", e.Verb, err)
		}
	}
	after, _ := d.Store.Counters(j.Name)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("counters changed: %v, then %v", before, after)
	}
	if got, _ := d.Store.Item(it.ID); got.Status != store.Started {
		t.Fatalf("the item is %s, want started", got.Status)
	}
}

// The item list and one item come with the counters of their scope and the limits of the job.
func TestItemsGetTheCountersOfTheirScope(t *testing.T) {
	d, j, _ := progressDaemon(t, describeProgress)
	j.Limit.Counters = map[string]int{"fixes": 3}
	raise(t, d, j.Name, "c", "CUE-1#5", "fixes", nil)
	raise(t, d, j.Name, "e", "CUE-1#5", "merges", nil)
	raise(t, d, j.Name, "f", "CUE-1#6", "fixes", nil)
	items, _ := d.Store.Items(j.Name, nil, 50)
	d.withCounters(items)
	by := map[string]store.Item{}
	for _, it := range items {
		by[it.SourceID] = it
	}
	if got := by["a"].Counters; len(got) != 0 {
		t.Fatalf("an item with no scope has counters %v", got)
	}
	want := []string{"CUE-1#5 fixes 1/3", "CUE-1#5 merges 1"}
	if got := by["c"].CounterLines(); !reflect.DeepEqual(got, want) {
		t.Fatalf("lines = %v, want %v", got, want)
	}
	if got := by["f"].CounterLines(); !reflect.DeepEqual(got, []string{"CUE-1#6 fixes 1/3"}) {
		t.Fatalf("lines = %v", got)
	}
}
