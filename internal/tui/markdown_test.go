package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/muesli/termenv"
)

func withColour(t *testing.T) {
	t.Helper()
	lipgloss.SetColorProfile(termenv.ANSI256)
	setPalette(true)
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii); setPalette(true) })
}

func TestInlineCodeHasTheCodeAccent(t *testing.T) {
	withColour(t)
	got := mdInline("Run `cue retry item:icw4f` now.")
	if !strings.Contains(got, stCode.Render("cue retry item:icw4f")) {
		t.Errorf("code span not in the code accent: %q", got)
	}
	if strings.Contains(ansi.Strip(got), "`") {
		t.Errorf("backticks shown: %q", ansi.Strip(got))
	}
	if ansi.Strip(got) != "Run cue retry item:icw4f now." {
		t.Errorf("text changed: %q", ansi.Strip(got))
	}
}

func TestLinksAreHyperlinks(t *testing.T) {
	withColour(t)
	got := mdInline("See [the release](https://github.com/a/b/releases/tag/deploy-6) or https://example.com/x.")
	if !strings.Contains(got, "\x1b]8;;https://github.com/a/b/releases/tag/deploy-6\x1b\\") {
		t.Errorf("no hyperlink for the Markdown link: %q", got)
	}
	if !strings.Contains(got, "\x1b]8;;https://example.com/x\x1b\\") {
		t.Errorf("bare URL not linked, or its full stop was taken in: %q", got)
	}
	if s := ansi.Strip(got); s != "See the release or https://example.com/x." {
		t.Errorf("shown text = %q", s)
	}
	if w := lipgloss.Width(got); w != len("See the release or https://example.com/x.") {
		t.Errorf("width counts the link target: %d", w)
	}
}

func TestEmphasis(t *testing.T) {
	withColour(t)
	got := mdInline("**bold**, *italic*, ~~gone~~, and a glob in code `~/code/**`")
	for _, want := range []string{stBold.Render("bold"), stItalic.Render("italic"), stStrike.Render("gone"), stCode.Render("~/code/**")} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if s := ansi.Strip(got); s != "bold, italic, gone, and a glob in code ~/code/**" {
		t.Errorf("shown text = %q", s)
	}
	// A lone * and arithmetic stay as they are.
	if s := ansi.Strip(mdInline("2 * 3 = 6 and a*b")); s != "2 * 3 = 6 and a*b" {
		t.Errorf("stray asterisks changed: %q", s)
	}
}

func TestQuestionKeepsItsColourAroundCode(t *testing.T) {
	withColour(t)
	got := mdInlineIn("Merge `card-0009` into main?", stAmber)
	if !strings.HasSuffix(got, stAmber.Render(" into main?")) || !strings.HasPrefix(got, stAmber.Render("Merge ")) {
		t.Errorf("the text after the code span lost the amber: %q", got)
	}
}

func TestWrappedLinesFitWithLinksAndCode(t *testing.T) {
	withColour(t)
	text := "The gate starts `cueboard serve --addr 127.0.0.1:7471` and the agent opens " +
		"[the web board](http://127.0.0.1:7471/) to check each card, then files a card with `./bin/board new`."
	for _, l := range mdLines(text, 40) {
		if w := lipgloss.Width(l); w > 40 {
			t.Errorf("line is %d wide, more than 40: %q", w, ansi.Strip(l))
		}
	}
}

func TestNoColourKeepsCodeAndLinksVisible(t *testing.T) {
	lipgloss.SetColorProfile(termenv.ANSI256) // attributes render; colours are what setNoColor drops
	setNoColor()
	t.Cleanup(func() { lipgloss.SetColorProfile(termenv.Ascii); setPalette(true) })
	if got := mdInline("`x`"); got != lipgloss.NewStyle().Bold(true).Render("x") {
		t.Errorf("code without colour = %q, want bold", got)
	}
	if got := mdInline("[t](https://e.com)"); !strings.Contains(got, lipgloss.NewStyle().Underline(true).Render("t")) {
		t.Errorf("link without colour = %q, want underlined", got)
	}
}

func TestCodeBlockUsesTheDimCodeAccent(t *testing.T) {
	withColour(t)
	lines := mdLines("Before\n```\ngo test ./...\n```\nAfter", 80)
	if len(lines) != 3 || !strings.Contains(lines[1], stCodeBlock.Render("go test ./...")) {
		t.Errorf("code block = %q", lines)
	}
}
