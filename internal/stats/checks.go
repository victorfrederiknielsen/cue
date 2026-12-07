package stats

import (
	"sort"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

// MinMedian is the fewest rows that a median needs to be shown.
const MinMedian = 5

// UnknownKind is the trigger kind of a check that was logged before the upgrade.
const UnknownKind = "unknown"

// KindCount is the number of checks that one trigger kind started.
type KindCount struct {
	Kind string `json:"kind"`
	N    int    `json:"n"`
}

// CheckStat sums up the gate checks of one job.
type CheckStat struct {
	Job    string      `json:"job"`
	Checks int         `json:"checks"` // checks that were not dry runs
	Kinds  []KindCount `json:"kinds"`  // by count, most first
	Quiet  int         `json:"quiet"`  // checks with result quiet
	// MedianMS is the median duration over the checks that record a trigger; Measured is
	// how many there are.
	MedianMS int64 `json:"median_ms"`
	Measured int   `json:"measured"`
	// MedianDelay is the median of started_at - change_at in seconds over the checks that
	// found work and have a change time; Delayed is how many there are. A check without
	// deliveries gives an upper bound, so the delay is "at most".
	MedianDelay int64 `json:"median_delay"`
	Delayed     int   `json:"delayed"`
	// Push says that the job has trigger.webhook. The daemon sets it; it is not stored.
	Push bool `json:"push"`
	// Missed counts the interval checks that started a run with no delivery. MissedResync
	// counts the resync checks that did the same. Both mean that the push path did not
	// announce a change.
	Missed       int `json:"missed"`
	MissedResync int `json:"missed_resync"`
}

// QuietShare is the part of the checks that found nothing, from 0 to 1.
func (c CheckStat) QuietShare() float64 {
	if c.Checks == 0 {
		return 0
	}
	return float64(c.Quiet) / float64(c.Checks)
}

// checkStats reads the gate checks of the period and sums them up per job. It skips hook
// rows, dry checks, and the rows that a full queue skipped or a progress report dropped.
func checkStats(st *store.Store, job string, from time.Time) ([]CheckStat, error) {
	q := `SELECT job, result, "trigger", started_at, duration_ms, change_at, announced FROM gate_checks
		WHERE hook = '' AND dry = 0 AND result NOT IN ('skipped','dropped')`
	var args []any
	if job != "" {
		q += ` AND job = ?`
		args = append(args, job)
	}
	if !from.IsZero() {
		q += ` AND at >= ?`
		args = append(args, from.Unix())
	}
	rows, err := st.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type acc struct {
		CheckStat
		kinds            map[string]int
		durations, delay []int64
	}
	byJob := map[string]*acc{}
	for rows.Next() {
		var name, result, trigger string
		var startedAt, durationMS, changeAt, announced int64
		if err := rows.Scan(&name, &result, &trigger, &startedAt, &durationMS, &changeAt, &announced); err != nil {
			return nil, err
		}
		a := byJob[name]
		if a == nil {
			a = &acc{CheckStat: CheckStat{Job: name}, kinds: map[string]int{}}
			byJob[name] = a
		}
		a.Checks++
		if result == "quiet" {
			a.Quiet++
		}
		if trigger == "" {
			a.kinds[UnknownKind]++
			continue
		}
		a.kinds[trigger]++
		if result == "items" && announced == 0 {
			switch trigger {
			case "interval":
				a.Missed++
			case "resync":
				a.MissedResync++
			}
		}
		a.durations = append(a.durations, durationMS)
		if changeAt > 0 {
			a.delay = append(a.delay, startedAt-changeAt)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	var out []CheckStat
	for _, a := range byJob {
		for k, n := range a.kinds {
			a.Kinds = append(a.Kinds, KindCount{Kind: k, N: n})
		}
		sort.Slice(a.Kinds, func(i, j int) bool {
			if a.Kinds[i].N != a.Kinds[j].N {
				return a.Kinds[i].N > a.Kinds[j].N
			}
			return a.Kinds[i].Kind < a.Kinds[j].Kind
		})
		a.Measured, a.MedianMS = len(a.durations), median(a.durations)
		a.Delayed, a.MedianDelay = len(a.delay), median(a.delay)
		out = append(out, a.CheckStat)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Job < out[j].Job })
	return out, nil
}

// median returns the middle value of xs, or the mean of the two middle values; 0 for none.
func median(xs []int64) int64 {
	if len(xs) == 0 {
		return 0
	}
	s := append([]int64(nil), xs...)
	sort.Slice(s, func(i, j int) bool { return s[i] < s[j] })
	if n := len(s); n%2 == 0 {
		return (s[n/2-1] + s[n/2]) / 2
	}
	return s[len(s)/2]
}
