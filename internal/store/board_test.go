package store

import (
	"encoding/json"
	"sort"
	"testing"
)

// boardSeed adds one item to a job and sets its status and times.
func boardSeed(t *testing.T, s *Store, job, src, key, status string, updated, ended int64) {
	t.Helper()
	if err := s.EnsureJob(job); err != nil {
		t.Fatal(err)
	}
	_, v := s.Cursor(job)
	if _, err := s.CommitGate(job, v, nil, []GateItem{{ID: src, Title: src, Key: key, Data: json.RawMessage(`{"title":"t"}`)}}, nil, job); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.Exec(`UPDATE items SET status=?, updated=?, ended=? WHERE job=? AND source_id=?`, status, updated, ended, job, src); err != nil {
		t.Fatal(err)
	}
}

func sources(items []Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Job+"/"+it.SourceID)
	}
	sort.Strings(out)
	return out
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestBoardItems(t *testing.T) {
	s := open(t)
	boardSeed(t, s, "j", "open", "A", Ready, 900, 0)
	boardSeed(t, s, "j", "old", "A", Done, 100, 100)
	boardSeed(t, s, "j", "recent", "B", Done, 500, 500)
	boardSeed(t, s, "j", "gone", "B", Gone, 600, 0)
	boardSeed(t, s, "k", "other", "A", Ready, 900, 0)

	got, err := s.BoardItems([]string{"j"}, 300)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"j/gone", "j/open", "j/recent"}; !equal(sources(got), want) {
		t.Errorf("BoardItems since 300 = %v, want %v", sources(got), want)
	}
	if len(got) > 0 && string(got[0].Data) != `{"title":"t"}` {
		t.Errorf("Data = %s", got[0].Data)
	}

	got, _ = s.BoardItems([]string{"j"}, 0)
	if len(got) != 4 {
		t.Errorf("BoardItems since 0 = %v, want 4 items", sources(got))
	}
	if got, _ := s.BoardItems(nil, 0); len(got) != 0 {
		t.Errorf("BoardItems of no job = %v", sources(got))
	}
}

func TestItemsByKeys(t *testing.T) {
	s := open(t)
	boardSeed(t, s, "j", "open", "A", Ready, 900, 0)
	boardSeed(t, s, "j", "old", "A", Done, 100, 100)
	boardSeed(t, s, "k", "other", "A", Ready, 900, 0)
	boardSeed(t, s, "k", "b", "B", Ready, 900, 0)

	got, err := s.ItemsByKeys([]string{"A"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"j/old", "j/open", "k/other"}; !equal(sources(got), want) {
		t.Errorf("ItemsByKeys A = %v, want %v", sources(got), want)
	}
	got, _ = s.ItemsByKeys([]string{"A"}, 300)
	if want := []string{"j/open", "k/other"}; !equal(sources(got), want) {
		t.Errorf("ItemsByKeys A since 300 = %v, want %v", sources(got), want)
	}
	got, _ = s.ItemsByKeys([]string{"A", "B"}, 300)
	if len(got) != 3 {
		t.Errorf("ItemsByKeys A and B = %v", sources(got))
	}
	if got, _ := s.ItemsByKeys(nil, 0); len(got) != 0 {
		t.Errorf("ItemsByKeys of no key = %v", sources(got))
	}
}
