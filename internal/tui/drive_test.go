package tui

// TestDrive runs the TUI against a running daemon, feeds it keys from a script, and
// writes each screen as plain text, as text with style tags, and as HTML.
//
//	CUE_DRIVE_SCRIPT=flows.txt CUE_DRIVE_OUT=shots go test ./internal/tui -run TestDrive
//
// Script lines: "size W H", "key K", "type TEXT", "wait MS", "idle", "run ID", "shot NAME". A key is a
// rune, or enter, esc, tab, up, down, backspace, ctrl+s, space.
//
// test/drive/lifecycle.txt is the script for the lifecycle rows of the Jobs tab. It runs on
// the daemon that test/jobs-fixture.sh starts.

import (
	"bufio"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/daemon"
)

func TestDrive(t *testing.T) {
	script, out := os.Getenv("CUE_DRIVE_SCRIPT"), os.Getenv("CUE_DRIVE_OUT")
	if script == "" || out == "" {
		t.Skip("CUE_DRIVE_SCRIPT and CUE_DRIVE_OUT are not set")
	}
	lipgloss.SetColorProfile(termenv.ANSI256)
	os.MkdirAll(out, 0o755)
	c, err := client.New()
	if err != nil {
		t.Fatal(err)
	}
	m := newModel(c, nil)
	m.w, m.h = 110, 32
	m = settle(m, m.load(), 0)

	f, err := os.Open(script)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var index []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		verb, arg, _ := strings.Cut(line, " ")
		switch verb {
		case "size":
			fmt.Sscanf(arg, "%d %d", &m.w, &m.h)
		case "idle":
			// The time passes in which a message fades from the tooltip line.
			m.flashAt = time.Time{}
		case "wait":
			ms, _ := strconv.Atoi(arg)
			time.Sleep(time.Duration(ms) * time.Millisecond)
			m = settle(m, m.load(), 0)
		case "key":
			nm, cmd := m.Update(keyMsg(arg))
			m = settle(nm.(model), cmd, 0)
			if m.form == nil {
				m = settle(m, m.load(), 0)
			}
		case "run":
			// Opens one run's screen directly: "run <id>".
			m.runID = arg
			m = m.open(scRun)
			m = settle(m, m.load(), 0)
		case "type":
			for _, r := range arg {
				nm, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
				m = settle(nm.(model), cmd, 0)
			}
		case "shot":
			view := m.View()
			write := func(ext, s string) { os.WriteFile(filepath.Join(out, arg+ext), []byte(s), 0o644) }
			write(".txt", ansiRe.ReplaceAllString(view, ""))
			write(".tags.txt", tagged(view))
			write(".html", htmlOf(view))
			index = append(index, fmt.Sprintf("%s (%dx%d)", arg, m.w, m.h))
		default:
			t.Fatalf("unknown script line %q", line)
		}
	}
	os.WriteFile(filepath.Join(out, "index.txt"), []byte(strings.Join(index, "\n")+"\n"), 0o644)
}

// TestDriveWhyScreens renders the Jobs tab at 80x24 with the answer of cue why for a paused
// job and for a job whose harness the model limit holds. With CUE_DRIVE_OUT set, it writes
// each screen as why-paused.txt, why-held.txt, and why-waiting.txt, for the summary of a review.
func TestDriveWhyScreens(t *testing.T) {
	screens := []struct {
		name string
		hold map[string]string
		why  daemon.Why
		want []string
	}{
		{"why-paused", map[string]string{},
			daemon.Why{Ref: "job:review-prs", Cause: daemon.CauseLimit, Text: "job:review-prs is paused by the lifecycle dev-cue", Action: "cue resume lifecycle:dev-cue"},
			[]string{"cause   limit", "paused by the lifecycle dev-cue", "action  cue resume lifecycle:dev-cue"}},
		{"why-held", map[string]string{"harness": "You've hit your 5-hour limit"},
			daemon.Why{Ref: "job:review-prs", Cause: daemon.CauseModelLimit, Text: "the model's usage limit holds the harness of job:review-prs",
				Evidence: []string{"hold: You've hit your 5-hour limit"}, Action: "wait for the limit to reset"},
			[]string{"cause   model_limit", "hold: You've hit your 5-hour limit", "action  wait for the limit to reset"}},
		// A job with no items whose last check gave two reasons (CUE-40.2).
		{"why-waiting", map[string]string{},
			daemon.Why{Ref: "job:review-prs", Cause: daemon.CauseDependency, Text: "2 tasks wait",
				Evidence: []string{"CUE-2:build: CUE-1 is not Done", "CUE-3:build: CUE-2 is not Done", "last check 5 min ago, trigger interval, result none"},
				Action:   "cue check job:review-prs"},
			[]string{"cause   dependency", "2 tasks wait", "CUE-2:build: CUE-1 is not Done", "CUE-3:build: CUE-2 is not Done", "action  cue check job:review-prs"}},
	}
	for _, s := range screens {
		m := fixture()
		m.w, m.h = 80, 24
		m.screen = scJobs
		m.cursor[scJobs] = 1
		m.data.jobs[1].State.Holds = s.hold
		m.data.why = &s.why
		view := ansiRe.ReplaceAllString(m.View(), "")
		for _, w := range s.want {
			if !strings.Contains(view, w) {
				t.Errorf("%s: the screen does not contain %q:\n%s", s.name, w, view)
			}
		}
		if out := os.Getenv("CUE_DRIVE_OUT"); out != "" {
			os.MkdirAll(out, 0o755)
			os.WriteFile(filepath.Join(out, s.name+".txt"), []byte(view), 0o644)
		}
	}
}

func keyMsg(k string) tea.KeyMsg {
	switch k {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "tab":
		return tea.KeyMsg{Type: tea.KeyTab}
	case "up":
		return tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		return tea.KeyMsg{Type: tea.KeyDown}
	case "ctrl+s":
		return tea.KeyMsg{Type: tea.KeyCtrlS}
	case "backspace":
		return tea.KeyMsg{Type: tea.KeyBackspace}
	case "space":
		return tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

// settle runs a command and feeds its messages back, without timers that never end.
func settle(m model, cmd tea.Cmd, depth int) model {
	if cmd == nil || depth > 3 {
		return m
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(3 * time.Second):
		return m
	}
	switch msg := msg.(type) {
	case nil, tickMsg, tea.QuitMsg:
		return m
	case tea.BatchMsg:
		for _, c := range msg {
			m = settle(m, c, depth+1)
		}
		return m
	default:
		nm, next := m.Update(msg)
		return settle(nm.(model), next, depth+1)
	}
}

var ansiRe = regexp.MustCompile("\x1b\\[[0-9;]*m")

var colorNames = map[string]string{"244": "dim", "236": "selbg", "114": "green", "179": "amber", "174": "red", "110": "blue", "140": "violet"}

type sgr struct {
	bold, faint, rev bool
	fg, bg           string
}

func (s *sgr) apply(codes string) {
	parts := strings.Split(codes, ";")
	for i := 0; i < len(parts); i++ {
		switch p := parts[i]; p {
		case "", "0":
			*s = sgr{}
		case "1":
			s.bold = true
		case "2":
			s.faint = true
		case "7":
			s.rev = true
		case "22":
			s.bold, s.faint = false, false
		case "39":
			s.fg = ""
		case "49":
			s.bg = ""
		case "38", "48":
			if i+2 < len(parts) && parts[i+1] == "5" {
				if p == "38" {
					s.fg = parts[i+2]
				} else {
					s.bg = parts[i+2]
				}
				i += 2
			}
		}
	}
}

func (s sgr) tag() string {
	var t []string
	if s.fg != "" {
		t = append(t, name(s.fg))
	}
	if s.bg != "" {
		t = append(t, "bg:"+name(s.bg))
	}
	if s.bold {
		t = append(t, "bold")
	}
	if s.faint {
		t = append(t, "faint")
	}
	if s.rev {
		t = append(t, "reverse")
	}
	return strings.Join(t, ",")
}

func name(c string) string {
	if n, ok := colorNames[c]; ok {
		return n
	}
	return "c" + c
}

// segments splits styled text into runs of one style.
func segments(s string, emit func(st sgr, text string)) {
	var st sgr
	for {
		loc := ansiRe.FindStringIndex(s)
		if loc == nil {
			emit(st, s)
			return
		}
		emit(st, s[:loc[0]])
		st.apply(s[loc[0]+2 : loc[1]-1])
		s = s[loc[1]:]
	}
}

func tagged(view string) string {
	var b strings.Builder
	segments(view, func(st sgr, text string) {
		if text == "" {
			return
		}
		if tg := st.tag(); tg != "" && strings.TrimSpace(text) != "" {
			for i, l := range strings.Split(text, "\n") {
				if i > 0 {
					b.WriteString("\n")
				}
				if l != "" {
					fmt.Fprintf(&b, "{%s:%s}", tg, l)
				}
			}
			return
		}
		b.WriteString(text)
	})
	return b.String()
}

var hex = map[string]string{"244": "#808080", "236": "#303030", "114": "#87d787", "179": "#d7af5f", "174": "#d78787", "110": "#87afd7", "140": "#af87d7"}

func xterm(c string) string {
	if h, ok := hex[c]; ok {
		return h
	}
	n, err := strconv.Atoi(c)
	if err != nil {
		return ""
	}
	switch {
	case n < 16:
		base := []string{"#000000", "#cd0000", "#00cd00", "#cdcd00", "#0000ee", "#cd00cd", "#00cdcd", "#e5e5e5",
			"#7f7f7f", "#ff0000", "#00ff00", "#ffff00", "#5c5cff", "#ff00ff", "#00ffff", "#ffffff"}
		return base[n]
	case n < 232:
		n -= 16
		lv := []int{0, 95, 135, 175, 215, 255}
		return fmt.Sprintf("#%02x%02x%02x", lv[n/36], lv[n/6%6], lv[n%6])
	default:
		g := 8 + (n-232)*10
		return fmt.Sprintf("#%02x%02x%02x", g, g, g)
	}
}

func htmlOf(view string) string {
	var b strings.Builder
	segments(view, func(st sgr, text string) {
		if text == "" {
			return
		}
		var css []string
		if st.fg != "" {
			css = append(css, "color:"+xterm(st.fg))
		}
		if st.bg != "" {
			css = append(css, "background:"+xterm(st.bg))
		}
		if st.bold {
			css = append(css, "font-weight:700")
		}
		if st.faint {
			css = append(css, "opacity:.6")
		}
		if len(css) == 0 {
			b.WriteString(html.EscapeString(text))
			return
		}
		fmt.Fprintf(&b, `<span style="%s">%s</span>`, strings.Join(css, ";"), html.EscapeString(text))
	})
	return b.String()
}
