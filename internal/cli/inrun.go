package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/victorfrederiknielsen/cue/internal/client"
	"github.com/victorfrederiknielsen/cue/internal/guard"
	"github.com/victorfrederiknielsen/cue/internal/protocol"
	"github.com/victorfrederiknielsen/cue/internal/shim"
	"github.com/victorfrederiknielsen/cue/internal/store"
)

// cmdHook is the harness's pre-call hook. It fails closed: any error denies the call.
func cmdHook(args []string) int {
	deny := func(reason string) int {
		fmt.Fprintln(os.Stderr, "cue guard: "+reason)
		return 2
	}
	sock := os.Getenv("CUE_GUARD_SOCKET")
	if sock == "" {
		return deny("CUE_GUARD_SOCKET is not set")
	}
	raw, err := io.ReadAll(io.LimitReader(os.Stdin, 16<<20))
	if err != nil {
		return deny("cannot read the hook input")
	}
	var call guard.Call
	if err := json.Unmarshal(raw, &call); err != nil || call.Tool == "" {
		return deny("cannot parse the hook input")
	}
	resp, err := protocol.Call(sock, protocol.Request{Op: "guard", Call: &call}, 2*time.Second)
	if err != nil {
		return deny("the shim did not answer: " + err.Error())
	}
	if !resp.OK || resp.Decision == nil {
		return deny("the shim refused: " + resp.Error)
	}
	d := resp.Decision
	out := map[string]any{"hookEventName": "PreToolUse"}
	if d.Allow {
		out["permissionDecision"] = "allow"
		out["permissionDecisionReason"] = "cue guard: " + d.Rule
		if len(d.Rewrite) > 0 {
			in := map[string]any{}
			for k, v := range call.Input {
				in[k] = v
			}
			for k, v := range d.Rewrite {
				in[k] = v
			}
			out["updatedInput"] = in
		}
	} else {
		out["permissionDecision"] = "deny"
		out["permissionDecisionReason"] = "cue guard refused (" + d.Rule + "): " + d.Reason
	}
	b, _ := json.Marshal(map[string]any{"hookSpecificOutput": out})
	if _, err := os.Stdout.Write(append(b, '\n')); err != nil {
		return deny("cannot write the decision: " + err.Error())
	}
	return 0
}

// cmdReport reports progress from inside a run.
func cmdReport(args []string) int {
	sock := os.Getenv("CUE_REPORT_SOCKET")
	if sock == "" {
		fmt.Fprintln(os.Stderr, "cue report works only inside a cue run (CUE_REPORT_SOCKET is not set)")
		return 1
	}
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, reportUsage)
		return 1
	}
	req := protocol.Request{Op: "report", Verb: args[0]}
	rest := args[1:]
	switch args[0] {
	case "probe":
	case "summary":
		text, err := summaryText(rest)
		if err != nil {
			fmt.Fprintln(os.Stderr, "cue report summary: "+err.Error())
			return 1
		}
		req.Text = text
	case "progress":
		var words []string
		for _, a := range rest {
			if a == "--step" {
				req.Step = true
				continue
			}
			words = append(words, a)
		}
		if len(words) < 2 || strings.TrimSpace(strings.Join(words[1:], " ")) == "" {
			fmt.Fprintln(os.Stderr, "cue report progress needs an item and a text")
			return 1
		}
		req.Item, req.Text = words[0], strings.Join(words[1:], " ")
	case "started", "done":
		if len(rest) < 1 {
			fmt.Fprintf(os.Stderr, "cue report %s needs an item\n", args[0])
			return 1
		}
		req.Item = rest[0]
	case "failed", "needs-input":
		if len(rest) < 2 {
			fmt.Fprintf(os.Stderr, "cue report %s needs an item and a text\n", args[0])
			return 1
		}
		req.Item, req.Text = rest[0], strings.Join(rest[1:], " ")
	default:
		fmt.Fprintf(os.Stderr, "unknown report %q\n", args[0])
		return 1
	}
	resp, err := reportCall(sock, req, 10*time.Second)
	if err != nil {
		if req.Verb == "progress" {
			// The shim answered with a refusal, such as an item that is not in the run.
			if resp.Error != "" {
				fmt.Fprintln(os.Stderr, "cue report progress: "+resp.Error)
				return 1
			}
			// A progress report has no side effect on the item, so the run goes on.
			fmt.Fprintln(os.Stderr, "cue report progress: not sent ("+err.Error()+"). Go on with the work.")
			return 0
		}
		if req.Verb == "summary" {
			// The verb has no item, so the message does not say to stop the item.
			fmt.Fprintln(os.Stderr, "cue report summary: "+err.Error())
			return 1
		}
		fmt.Fprintln(os.Stderr, "cue report failed: "+err.Error()+". Stop working on this item.")
		return 1
	}
	fmt.Println("ok")
	for _, g := range resp.Gone {
		fmt.Printf("gone: %s (the work no longer exists; stop it)\n", g)
	}
	return 0
}

// summaryText builds the outcome text of `cue report summary`. The words before the first
// flag are the first line. The flags are --result, --not-done, and --waits. A value is cut
// at its first newline, so each field has one line.
func summaryText(args []string) (string, error) {
	var words []string
	var o store.Outcome
	seenFlag := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			if seenFlag {
				return "", fmt.Errorf("the first line comes before the flags; found %q after a flag value", a)
			}
			words = append(words, a)
			continue
		}
		seenFlag = true
		var field *string
		switch a {
		case "--result":
			field = &o.Result
		case "--not-done":
			field = &o.NotDone
		case "--waits":
			field = &o.Waits
		default:
			return "", fmt.Errorf("unknown flag %s; the flags are --result, --not-done, and --waits", a)
		}
		if i+1 >= len(args) {
			return "", fmt.Errorf("%s needs a value", a)
		}
		i++
		*field = firstLine(args[i])
	}
	o.Line = firstLine(strings.Join(words, " "))
	return o.String(), nil
}

// firstLine is s up to its first newline, without surrounding space.
func firstLine(s string) string {
	l, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(l)
}

// reportCall sends a report to the shim. Tests replace it.
var reportCall = protocol.Call

const reportUsage = `usage: cue report <verb> ...
  probe
  started <item>
  progress <item> [--step] <text>
  done <item>
  failed <item> <reason>
  needs-input <item> <question>
  summary <first line> [--result <link>] [--not-done <text>] [--waits <text>]
`

// cmdExec runs one command that the guard approved, with its granted secret.
func cmdExec(args []string) int {
	grant, spike, test := "", "", ""
	i := 0
	for i < len(args) {
		if args[i] == "--test" && i+1 < len(args) {
			test = args[i+1]
			i += 2
			continue
		}
		if args[i] == "--grant" && i+1 < len(args) {
			grant = args[i+1]
			i += 2
			continue
		}
		if args[i] == "--spike" && i+1 < len(args) {
			spike = args[i+1]
			i += 2
			continue
		}
		if args[i] == "--" {
			i++
			break
		}
		i++
	}
	argv := args[i:]
	if spike != "" && grant == "" && test == "" {
		return execSpike(spike, argv)
	}
	if test != "" && grant == "" && spike == "" {
		return execTest(test, argv)
	}
	if grant == "" || spike != "" || test != "" || len(argv) == 0 {
		fmt.Fprintln(os.Stderr, "usage: cue exec --grant <id> -- <command>\n       cue exec --spike <timeout> -- <path of run.sh>\n       cue exec --test <timeout> -- go test [flags] [packages]")
		return 1
	}
	sock := os.Getenv("CUE_REPORT_SOCKET")
	cmdJSON, _ := json.Marshal(argv)
	resp, err := protocol.Call(sock, protocol.Request{Op: "grant", Grant: grant, Command: string(cmdJSON)}, 5*time.Second)
	if err != nil {
		fmt.Fprintln(os.Stderr, "cue exec: "+err.Error())
		return 1
	}
	path, err := exec.LookPath(argv[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, "cue exec: "+err.Error())
		return 127
	}
	if err := syscall.Exec(path, argv, grantEnv(os.Environ(), resp.Name, resp.Secret)); err != nil {
		fmt.Fprintln(os.Stderr, "cue exec: "+err.Error())
		return 1
	}
	return 0
}

// ghConfigDir is the gh configuration folder of a granted command: an empty folder that
// only root can write. The run may not read ~/.config/gh/hosts.yml, and gh stops when it
// cannot read its hosts file. A folder that the run could write could hold gh settings,
// such as http_unix_socket, that send the token somewhere else.
const ghConfigDir = "/var/empty"

// grantEnv is the environment of a granted command: base, the secret under its name, and
// settings that keep git and gh from reading configuration that the run could have written.
// A variable of base that grantEnv sets is dropped from base: Go programs such as gh read
// the first of two entries with one name.
func grantEnv(base []string, name, secret string) []string {
	var env []string
	for _, kv := range base {
		k, _, _ := strings.Cut(kv, "=")
		if k != name && k != "GITHUB_TOKEN" && !strings.HasPrefix(k, "GIT_CONFIG") &&
			k != "GIT_TERMINAL_PROMPT" && k != "GH_CONFIG_DIR" && k != "GH_NO_UPDATE_NOTIFIER" {
			env = append(env, kv)
		}
	}
	env = append(env, name+"="+secret,
		// git must not run hooks, helpers, or config that the run could have written.
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_COUNT=3",
		"GIT_CONFIG_KEY_0=core.hooksPath", "GIT_CONFIG_VALUE_0=/dev/null",
		"GIT_CONFIG_KEY_1=credential.helper", "GIT_CONFIG_VALUE_1=",
		"GIT_CONFIG_KEY_2=core.fsmonitor", "GIT_CONFIG_VALUE_2=false",
		"GH_CONFIG_DIR="+ghConfigDir, "GH_NO_UPDATE_NOTIFIER=1")
	if name == "GH_TOKEN" {
		env = append(env, "GITHUB_TOKEN="+secret)
	}
	return env
}

// cmdShim supervises one run.
func cmdShim(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: cue shim <run dir>")
		return 1
	}
	return shim.Run(args[0], func(runID, name string) (map[string]string, error) {
		c, err := client.New()
		if err != nil {
			return nil, err
		}
		path := "/secrets/" + runID
		if name != "" {
			path += "?name=" + url.QueryEscape(name)
		}
		var out map[string]string
		err = c.Get(path, &out)
		return out, err
	})
}
