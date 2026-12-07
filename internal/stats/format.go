package stats

import (
	"fmt"
	"strings"
	"time"
)

// Tokens writes a token count as 940, 38.0k, or 8.1M.
func Tokens(n int64) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 1_000_000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	}
	return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
}

// Money writes dollars with cents.
func Money(f float64) string { return fmt.Sprintf("$%.2f", f) }

// Duration writes seconds as 54s, 1m04s, or 2h05m.
func Duration(sec int64) string {
	switch {
	case sec <= 0:
		return ""
	case sec < 60:
		return fmt.Sprintf("%ds", sec)
	case sec < 3600:
		return fmt.Sprintf("%dm%02ds", sec/60, sec%60)
	}
	return fmt.Sprintf("%dh%02dm", sec/3600, sec%3600/60)
}

// Millis writes milliseconds as 40ms, 1.2s, or 1m04s.
func Millis(ms int64) string {
	switch {
	case ms < 1000:
		return fmt.Sprintf("%dms", ms)
	case ms < 10_000:
		return fmt.Sprintf("%.1fs", float64(ms)/1000)
	}
	return Duration((ms + 500) / 1000)
}

// CheckBlock writes the gate checks of one job as two lines: the checks by trigger kind,
// then the quiet share and the two medians. A median needs MinMedian rows. The delay is
// "at most", because a check without deliveries gives an upper bound.
func CheckBlock(c CheckStat) string {
	var kinds []string
	for _, k := range c.Kinds {
		kinds = append(kinds, fmt.Sprintf("%s %d", k.Kind, k.N))
	}
	median := func(n int, v string) string {
		if n < MinMedian {
			return "n/a"
		}
		return v
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s · %d checks · %s\n", c.Job, c.Checks, strings.Join(kinds, " · "))
	fmt.Fprintf(&b, "  %s quiet · median duration %s · median change to start at most %s",
		Percent(float64(c.Quiet), float64(c.Checks)),
		median(c.Measured, Millis(c.MedianMS)),
		median(c.Delayed, Duration(max(c.MedianDelay, 1))))
	b.WriteString("\n  " + MissedLine(c))
	return b.String()
}

// MissedLine writes the missed events of one job: the checks that started a run with no
// delivery. A job without trigger.webhook has none to miss, so it shows n/a.
func MissedLine(c CheckStat) string {
	if !c.Push {
		return "missed events: n/a"
	}
	return fmt.Sprintf("missed events: %d · interval %d · resync %d", c.Missed+c.MissedResync, c.Missed, c.MissedResync)
}

// Percent writes part of total as a whole percentage.
func Percent(part, total float64) string {
	if total <= 0 {
		return "0%"
	}
	return fmt.Sprintf("%.0f%%", part/total*100)
}

// Date writes a day as 16 Oct.
func Date(ts int64) string { return time.Unix(ts, 0).Format("2 Jan") }

// DayDate writes a day of the form 2006-01-02 as 16 Oct.
func DayDate(day string) string {
	t, err := time.ParseInLocation("2006-01-02", day, time.Local)
	if err != nil {
		return day
	}
	return t.Format("2 Jan")
}

// Since names a period for a person: "last 30 days", "last 12 hours", or "all time".
func Since(d time.Duration) string {
	switch {
	case d <= 0:
		return "all time"
	case d%(24*time.Hour) == 0 && d == 24*time.Hour:
		return "last day"
	case d%(24*time.Hour) == 0:
		return fmt.Sprintf("last %d days", d/(24*time.Hour))
	case d%time.Hour == 0:
		return fmt.Sprintf("last %d hours", d/time.Hour)
	}
	return "last " + d.String()
}

// SparkZero is the cell of a day without cost.
const SparkZero = '·'

var sparkLevels = []rune("▁▂▃▄▅▆▇█")

// Spark draws one cell per value against hi: · for zero, ▁ for the smallest cost.
func Spark(vals []float64, hi float64) []rune {
	out := make([]rune, len(vals))
	for i, v := range vals {
		switch {
		case v <= 0 || hi <= 0:
			out[i] = SparkZero
		default:
			n := int(v / hi * 8)
			out[i] = sparkLevels[max(0, min(n, 8)-1)]
			if n == 0 {
				out[i] = sparkLevels[0]
			}
		}
	}
	return out
}

// Bar draws frac (0 to 1) of w cells with eighth blocks.
func Bar(frac float64, w int) string {
	if frac <= 0 || w <= 0 {
		return ""
	}
	frac = min(frac, 1)
	eighths := int(frac*float64(w)*8 + 0.5)
	if eighths == 0 {
		eighths = 1
	}
	s := strings.Repeat("█", eighths/8)
	if r := eighths % 8; r > 0 {
		s += string([]rune("▏▎▍▌▋▊▉")[r-1])
	}
	return s
}

// Max returns the largest value.
func Max(vals []float64) (float64, int) {
	hi, at := 0.0, -1
	for i, v := range vals {
		if v > hi {
			hi, at = v, i
		}
	}
	return hi, at
}
