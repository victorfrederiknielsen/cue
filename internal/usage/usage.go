// Package usage reads the token use and cost of a Claude Code session: from the
// stream-json events of a run, or from the session transcript that Claude Code writes.
package usage

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Usage is the token use of one run.
type Usage struct {
	Input      int64 `json:"input"`
	CacheWrite int64 `json:"cache_write"`
	CacheRead  int64 `json:"cache_read"`
	Output     int64 `json:"output"`
	Turns      int   `json:"turns"`
	Tools      int   `json:"tools"`
	Startup    int64 `json:"startup"` // the cache write of the first API call
	// StartupCost is what the start-up cache write cost.
	StartupCost float64 `json:"startup_cost"`
	Model       string  `json:"model"`
	Cost        float64 `json:"cost"`
	Source      string  `json:"source"` // events, transcript, or none
}

type msgUsage struct {
	Input      int64 `json:"input_tokens"`
	CacheWrite int64 `json:"cache_creation_input_tokens"`
	CacheRead  int64 `json:"cache_read_input_tokens"`
	Output     int64 `json:"output_tokens"`
	Cache      struct {
		W5m int64 `json:"ephemeral_5m_input_tokens"`
		W1h int64 `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

type line struct {
	Type      string `json:"type"`
	Timestamp string `json:"timestamp"`
	Sidechain bool   `json:"isSidechain"`
	Message   struct {
		ID      string    `json:"id"`
		Model   string    `json:"model"`
		Usage   *msgUsage `json:"usage"`
		Content []struct {
			Type string `json:"type"`
		} `json:"content"`
	} `json:"message"`
	// The result event of stream-json.
	TotalCost float64   `json:"total_cost_usd"`
	NumTurns  int       `json:"num_turns"`
	Usage     *msgUsage `json:"usage"`
}

// scan calls fn for each JSON line of a file.
func scan(path string, fn func(l line)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		var l line
		if json.Unmarshal(sc.Bytes(), &l) == nil {
			fn(l)
		}
	}
	return sc.Err()
}

// tally adds the assistant messages of a session to u. Claude Code writes one line per
// content block, each with the usage of the whole message, so a message counts once.
type tally struct {
	u      Usage
	seen   map[string]bool
	models map[string]int64
}

func newTally() *tally { return &tally{seen: map[string]bool{}, models: map[string]int64{}} }

func (t *tally) add(l line) {
	for _, c := range l.Message.Content {
		if c.Type == "tool_use" {
			t.u.Tools++
		}
	}
	mu := l.Message.Usage
	if mu == nil || l.Message.ID == "" || t.seen[l.Message.ID] {
		return
	}
	t.seen[l.Message.ID] = true
	if t.u.Turns == 0 {
		t.u.Startup = mu.CacheWrite
		w := *mu
		w.Input, w.Output, w.CacheRead = 0, 0, 0
		t.u.StartupCost = price(l.Message.Model, w)
	}
	t.u.Turns++
	t.u.Input += mu.Input
	t.u.CacheWrite += mu.CacheWrite
	t.u.CacheRead += mu.CacheRead
	t.u.Output += mu.Output
	t.u.Cost += price(l.Message.Model, *mu)
	t.models[l.Message.Model] += mu.Output + mu.Input + mu.CacheWrite
}

func (t *tally) model() string {
	best, n := "", int64(-1)
	for m, v := range t.models {
		if v > n || v == n && m < best {
			best, n = m, v
		}
	}
	return best
}

// FromEvents reads the usage of a run from its stream-json events. The result event has
// the totals and the cost; the assistant events have the start-up, turns, and tool calls.
// When the stream has no result event, the sums of the assistant events stand. The result
// of a resumed session reports the cost of the whole session, so for a resumed run the
// cost comes from the list prices of its own tokens.
func FromEvents(path string, resumed bool) (Usage, error) {
	t := newTally()
	var res *line
	err := scan(path, func(l line) {
		switch l.Type {
		case "assistant":
			t.add(l)
		case "result":
			r := l
			res = &r
		}
	})
	if err != nil {
		return Usage{}, err
	}
	u := t.u
	u.Model = t.model()
	u.Source = "events"
	if res != nil {
		u.Cost = res.TotalCost
		if res.NumTurns > 0 {
			u.Turns = res.NumTurns
		}
		if ru := res.Usage; ru != nil {
			u.Input, u.CacheWrite, u.CacheRead, u.Output = ru.Input, ru.CacheWrite, ru.CacheRead, ru.Output
			if resumed {
				u.Cost = price(u.Model, *ru)
			}
		}
	}
	return u, nil
}

// TranscriptPath finds the transcript of a session under the Claude Code projects folder.
func TranscriptPath(home, session string) string {
	if session == "" {
		return ""
	}
	m, _ := filepath.Glob(filepath.Join(home, ".claude", "projects", "*", session+".jsonl"))
	if len(m) == 0 {
		return ""
	}
	return m[0]
}

// FromTranscript reads the usage of the part of a session between from and to: an attach
// resumes a session, so the transcript also holds the turns of the runs before it. The
// cost comes from the list prices of the models.
func FromTranscript(path string, from, to time.Time) (Usage, error) {
	t := newTally()
	err := scan(path, func(l line) {
		if l.Type != "assistant" {
			return
		}
		at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err != nil || at.Before(from) || !to.IsZero() && at.After(to) {
			return
		}
		t.add(l)
	})
	if err != nil {
		return Usage{}, err
	}
	u := t.u
	u.Model = t.model()
	u.Source = "transcript"
	return u, nil
}

// rates are list prices in dollars per million tokens: input, output, cache read. A cache
// write costs 1.25 times the input price for 5 minutes and 2 times for 1 hour.
var rates = map[string][3]float64{
	"opus-5-5":   {4, 20, 0.2},
	"opus-5":     {5, 25, 0.5},
	"opus-4":     {5, 25, 0.5},
	"sonnet-5-5": {2, 10, 0.1},
	"sonnet-5":   {2, 10, 0.2},
	"sonnet-4":   {3, 15, 0.3},
	"haiku-5-5":  {0.1, 0.5, 0.01},
	"haiku-4":    {1, 5, 0.1},
	"fable-5":    {10, 50, 0.25},
}

func rate(model string) [3]float64 {
	best, n := rates["sonnet-5-5"], 0
	for k, r := range rates {
		if strings.Contains(model, k) && len(k) > n {
			best, n = r, len(k)
		}
	}
	return best
}

func price(model string, u msgUsage) float64 {
	r := rate(model)
	w5, w1 := u.Cache.W5m, u.Cache.W1h
	if w5+w1 != u.CacheWrite {
		w5, w1 = u.CacheWrite, 0
	}
	in := float64(u.Input) + 1.25*float64(w5) + 2*float64(w1)
	return (in*r[0] + float64(u.Output)*r[1] + float64(u.CacheRead)*r[2]) / 1e6
}
