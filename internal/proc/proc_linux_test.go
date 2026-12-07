package proc

import "testing"

func TestParseStat(t *testing.T) {
	line := "4242 (a) (b c) S 17 4240 4240 0 -1 4194560 100 0 0 0 1 2 0 0 20 0 1 0 98765 1000 10 18446744073709551615\n"
	got, err := parseStat([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	want := Info{PID: 4242, PPID: 17, PGID: 4240, Start: 98765, Comm: "a) (b c"}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	for _, bad := range []string{"", "12 no parens", "12 (x) S 1 2"} {
		if _, err := parseStat([]byte(bad)); err == nil {
			t.Errorf("parseStat(%q) gave no error", bad)
		}
	}
}

func TestMissingProcess(t *testing.T) {
	// PIDs on Linux are at most 4194304 (PID_MAX_LIMIT).
	const pid = 99999999
	if _, err := Get(pid); err == nil {
		t.Fatal("Get of a missing process gave no error")
	}
	if StartTime(pid) != 0 {
		t.Fatal("StartTime of a missing process is not 0")
	}
}
