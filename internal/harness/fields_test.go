package harness

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// The two system prompts in full, so that a change to either shows in review.
const goldenPlain = `You run inside cue, as run r1 of job j.
Before anything else, run the Bash command: cue report probe
The work items of this run are in the JSON file /in.json (also in the CUE_INPUT environment variable). Read it first, with the Read tool.
For each item, by its ref (such as item:i4k2q):
- Run "cue report started <ref>" before you do anything that has side effects.
- Run "cue report done <ref>" when the item is finished.
- Run "cue report failed <ref> \"<reason>\"" when the item cannot be done.
- Run "cue report needs-input <ref> \"<question>\"" when you need the user, then go on with the next item.
If a cue report command fails, stop working on that item.
A guard checks every tool call against this job's policy and refuses what is not allowed. Do not try to work around a refusal; report the item as failed instead.
Write gh commands with an explicit --repo before the other flags, and give each outbound command as a single command, not chained with others, with each flag and its value as separate words.`

const goldenContext = `You run inside cue, as run r1 of job j.
Before anything else, run the Bash command: cue report probe
The work items of this run are in the JSON file /in.json (also in the CUE_INPUT environment variable). The first message has ` + "`input.json`" + ` as it was at the start, and the context files that the gate marked. Read a file with the Read tool only when its block says so. A ` + "`cue report`" + ` answer lists the items that became gone.
For each item, by its ref (such as item:i4k2q):
- Run "cue report started <ref>" before you do anything that has side effects.
- Run "cue report done <ref>" when the item is finished.
- Run "cue report failed <ref> \"<reason>\"" when the item cannot be done.
- Run "cue report needs-input <ref> \"<question>\"" when you need the user, then go on with the next item.
If a cue report command fails, stop working on that item.
A guard checks every tool call against this job's policy and refuses what is not allowed. Do not try to work around a refusal; report the item as failed instead.
Write gh commands with an explicit --repo before the other flags, and give each outbound command as a single command, not chained with others, with each flag and its value as separate words.`

func TestSystemPromptGolden(t *testing.T) {
	if got := SystemPrompt("r1", "j", "/in.json"); got != goldenPlain {
		t.Errorf("plain prompt changed:\n%s", got)
	}
	if got := SystemPromptContext("r1", "j", "/in.json"); got != goldenContext {
		t.Errorf("context prompt changed:\n%s", got)
	}
}

func TestOnlyARunGetsItsContextOnStdin(t *testing.T) {
	j := &job.Job{Name: "j", Harness: "claude-code", Cwd: t.TempDir(), Permission: "auto"}
	for _, c := range []struct {
		mode    Mode
		context bool
		stdin   bool
	}{
		{ModeRun, true, true},
		{ModeRun, false, false},
		{ModeReply, true, false},
		{ModeAttach, true, false},
	} {
		dir := t.TempDir()
		l, err := ClaudeCode{}.Build(Request{Job: j, RunID: "r1", RunDir: dir, Mode: c.mode, Prompt: "p", Session: "s",
			Context: c.context, ItemFields: ""})
		if err != nil {
			t.Fatal(err)
		}
		if l.ContextStdin != c.stdin {
			t.Errorf("mode %s context %v: ContextStdin = %v", c.mode, c.context, l.ContextStdin)
		}
		sys := ""
		for i, a := range l.Argv {
			if a == "--append-system-prompt" {
				sys = l.Argv[i+1]
			}
		}
		if got := strings.Contains(sys, "The first message has"); got != c.stdin {
			t.Errorf("mode %s context %v: the system prompt names the context = %v", c.mode, c.context, got)
		}
		// The context never goes into -p.
		if c.mode == ModeRun && l.Argv[2] != "p" {
			t.Errorf("argv = %v", l.Argv)
		}
	}
}

// The largest -p and environment that the shim can pass still start the process: the
// context is on stdin, so it does not count against the argument limit.
func TestAnExecWithALargeArgumentAndEnvironmentStarts(t *testing.T) {
	arg := strings.Repeat("a", 100<<10)
	cmd := exec.Command("true", "-p", arg)
	cmd.Env = append(os.Environ(), "CUE_BIG="+strings.Repeat("b", 16<<10))
	if err := cmd.Run(); err != nil {
		t.Fatalf("exec of true: %v", err)
	}
}

func TestSystemPromptGetsTheFieldTable(t *testing.T) {
	plain := SystemPrompt("r1", "j", "/in.json")
	with := SystemPrompt("r1", "j", "/in.json", "Item fields, from the gate's types.\n| field | type | meaning |")
	if !strings.HasPrefix(with, plain) || !strings.HasSuffix(with, "\n\nItem fields, from the gate's types.\n| field | type | meaning |") {
		t.Fatalf("prompt = %q", with)
	}
	if SystemPrompt("r1", "j", "/in.json", "  ") != plain {
		t.Fatal("an empty table changed the prompt")
	}
}
