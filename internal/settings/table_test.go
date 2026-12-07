package settings

import (
	"strings"
	"testing"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

func parseForTest(s string) (time.Duration, error) { return job.ParseDuration(s) }

// Every field of the job and config types is a row, or has a reason that it is not.
func TestEveryFieldHasADecision(t *testing.T) {
	for _, level := range []Level{LevelJob, LevelGlobal, LevelLifecycle} {
		rows := map[string]bool{}
		for _, r := range RowsFor(level) {
			rows[r.Key] = true
		}
		for _, k := range FieldKeys(level) {
			_, other := Other[k]
			switch {
			case rows[k] && other:
				t.Errorf("%s is a row and on the other list", k)
			case !rows[k] && !other:
				t.Errorf("%s is on neither list: decide whether the app edits it", k)
			}
		}
	}
}

// Every row names a field, and no row is on the other list or twice in the table.
func TestRowsNameRealFields(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range Rows {
		id := string(rune('0'+r.Level)) + r.Key
		if seen[id] {
			t.Errorf("row %s twice", r.Key)
		}
		seen[id] = true
		found := false
		for _, k := range FieldKeys(r.Level) {
			found = found || k == r.Key
		}
		if !found {
			t.Errorf("row %s is no field of its type", r.Key)
		}
		if r.Desc == "" || r.Default == "" {
			t.Errorf("row %s has no description or default", r.Key)
		}
	}
	for k := range Other {
		found := false
		for _, l := range []Level{LevelJob, LevelGlobal, LevelLifecycle} {
			for _, f := range FieldKeys(l) {
				found = found || f == k
			}
		}
		if !found {
			t.Errorf("%s on the other list is no field", k)
		}
	}
}

func TestParse(t *testing.T) {
	row := func(l Level, key string) Row {
		r, ok := Lookup(l, key)
		if !ok {
			t.Fatalf("no row %s", key)
		}
		return r
	}
	cases := []struct {
		level   Level
		key, in string
		want    string // the YAML text, "clear" for a clear, or "" for an error
	}{
		{LevelJob, "limit.daily_cost", "10", "10"},
		{LevelJob, "limit.daily_cost", "$10", "10"},
		{LevelJob, "limit.daily_cost", " 2.5 ", "2.5"},
		{LevelJob, "limit.daily_cost", "none", "clear"},
		{LevelJob, "limit.daily_cost", "", "clear"},
		{LevelJob, "limit.daily_cost", "10x", ""},
		{LevelJob, "limit.daily_cost", "0", ""},
		{LevelJob, "limit.daily_cost", "-3", ""},
		{LevelJob, "limit.daily_cost", "1e309", ""},
		{LevelJob, "limit.daily_cost", "NaN", ""},
		{LevelGlobal, "daily_cost", "none", ""},
		{LevelGlobal, "daily_cost", "50", "50"},
		{LevelGlobal, "max_runs", "6", "6"},
		{LevelGlobal, "max_runs", "0", ""},
		{LevelGlobal, "max_runs", "2.5", ""},
		{LevelGlobal, "max_runs_per_hour", "none", "0"},
		{LevelGlobal, "max_runs_per_hour", "0", "0"},
		{LevelGlobal, "max_runs_per_hour", "-1", ""},
		{LevelJob, "limit.max_runs", "0", "0"},
		{LevelGlobal, "keep_runs", "30d", "30d"},
		{LevelGlobal, "keep_runs", "30 d", ""},
		{LevelGlobal, "keep_runs", "0s", ""},
		{LevelJob, "limit.timeout", "45m", "45m"},
		{LevelJob, "limit.timeout", "soon", ""},
		{LevelJob, "limit.priority", "high", "high"},
		{LevelJob, "limit.priority", "urgent", ""},
		{LevelJob, "trigger.cron", "0 9 * * 1-5", "ok"},
		{LevelJob, "trigger.cron", "*/5 * * * *", "ok"},
		{LevelJob, "trigger.cron", "every day", ""},
		{LevelJob, "model", "sonnet", "sonnet"},
		{LevelJob, "model", "claude-sonnet-4-5[1m]", "ok"},
		{LevelJob, "model", "--dangerously-skip-permissions", ""},
		{LevelJob, "model", "-x", ""},
		{LevelJob, "model", "a b", ""},
		{LevelJob, "model", "", ""},
		{LevelJob, "gate.model", "--dangerously-skip-permissions", ""},
		{LevelJob, "gate.model", "haiku", "haiku"},
		{LevelGlobal, "notify", "grouped", "grouped"},
		{LevelGlobal, "notify", "a\nb", ""},
	}
	for _, tc := range cases {
		v, err := Parse(row(tc.level, tc.key), tc.in)
		switch {
		case tc.want == "" && err == nil:
			t.Errorf("%s %q was accepted as %q", tc.key, tc.in, v.Scalar.Text())
		case tc.want == "":
			if err.Error() == "" {
				t.Errorf("%s %q: the error has no words", tc.key, tc.in)
			}
		case err != nil:
			t.Errorf("%s %q: %v", tc.key, tc.in, err)
		case tc.want == "ok":
			// Accepted; the YAML text depends on the quoting that the encoder picks.
		case tc.want == "clear":
			if !v.Clear {
				t.Errorf("%s %q: not a clear", tc.key, tc.in)
			}
		case v.Scalar.Text() != tc.want:
			t.Errorf("%s %q = %q, want %q", tc.key, tc.in, v.Scalar.Text(), tc.want)
		}
	}
}

// The words that the form shows for a bad dollar amount are the ones of the spec.
func TestParseDollarMessage(t *testing.T) {
	r, _ := Lookup(LevelJob, "limit.daily_cost")
	_, err := Parse(r, "10x")
	if err == nil || err.Error() != "type a dollar amount above 0, such as 10" {
		t.Errorf("error = %v", err)
	}
}

func TestRaises(t *testing.T) {
	cases := []struct {
		key, old, new string
		want          bool
	}{
		{"daily_cost", "$20", "$50", true},
		{"daily_cost", "$20", "$10", false},
		{"daily_cost", "$20", "$20", false},
		{"max_runs", "4", "6", true},
		{"max_runs", "4", "2", false},
		{"max_runs_per_hour", "10", "none", true},
		{"max_runs_per_hour", "none", "10", false},
		{"max_runs_per_hour", "none", "none", false},
		{"max_runs_per_hour", "10", "20", true},
		{"max_gates", "2", "9", false},
	}
	for _, tc := range cases {
		r, _ := Lookup(LevelGlobal, tc.key)
		if got := Raises(r, tc.old, tc.new); got != tc.want {
			t.Errorf("Raises(%s, %s, %s) = %v, want %v", tc.key, tc.old, tc.new, got, tc.want)
		}
	}
}

func TestFormat(t *testing.T) {
	if got := FormatDollars(5); got != "$5" {
		t.Errorf("FormatDollars(5) = %s", got)
	}
	if got := FormatDollars(2.5); got != "$2.50" {
		t.Errorf("FormatDollars(2.5) = %s", got)
	}
	for in, want := range map[string]string{"30m": "30m", "2h": "2h", "90m": "1h30m", "7d": "7d", "45s": "45s", "1h": "1h"} {
		d, err := parseForTest(in)
		if err != nil {
			t.Fatal(err)
		}
		if got := FormatDuration(d); got != want {
			t.Errorf("FormatDuration(%s) = %s, want %s", in, got, want)
		}
	}
	if got := FormatDuration(0); got != "none" {
		t.Errorf("FormatDuration(0) = %s", got)
	}
}

func TestDisplayValue(t *testing.T) {
	r, _ := Lookup(LevelGlobal, "max_runs_per_hour")
	v, _ := Parse(r, "none")
	if got := DisplayValue(r, v); got != "none" {
		t.Errorf("none shows as %s", got)
	}
	d, _ := Lookup(LevelJob, "limit.daily_cost")
	v, _ = Parse(d, "10")
	if got := DisplayValue(d, v); got != "$10" {
		t.Errorf("10 shows as %s", got)
	}
	v, _ = Parse(d, "none")
	if got := DisplayValue(d, v); got != "none" {
		t.Errorf("a clear shows as %s", got)
	}
	if !strings.HasPrefix(DisplayValue(r, Value{Clear: true}), "none") {
		t.Error("a clear of the hourly cap does not show the default")
	}
}
