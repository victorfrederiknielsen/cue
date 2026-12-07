package job

import (
	"strings"
	"testing"
)

func TestMCPServers(t *testing.T) {
	base := "version: 1\nskill: x\ntrigger: {every: 3m}\n"
	cases := []struct{ name, body, want string }{
		{"declared", base + "policy: {mcp: [mcp__pw__browser_click]}\nmcp_servers: {pw: {command: npx, args: [-y, \"@playwright/mcp@0.0.83\"]}}\n", ""},
		{"dot form", base + "policy: {mcp: [pw.browser_click]}\nmcp_servers: {pw: {command: npx}}\n", ""},
		{"no command", base + "policy: {mcp: [mcp__pw__x]}\nmcp_servers: {pw: {args: [a]}}\n", "needs command"},
		{"bad name", base + "policy: {commands: [ls]}\nmcp_servers: {\"p w\": {command: x}}\n", "letters, digits"},
		{"undeclared tool", base + "policy: {mcp: [mcp__slack__send]}\nmcp_servers: {pw: {command: x}}\n", "no server \"slack\""},
		{"undeclared egress", base + "policy: {mcp: [mcp__pw__x], egress: [{mcp: mcp__slack__send, channel: C1}]}\nmcp_servers: {pw: {command: x}}\n", "no server \"slack\""},
		{"no servers, own setup", base + "policy: {mcp: [mcp__slack__send]}\n", ""},
	}
	for _, c := range cases {
		// LoadFile returns the problems as its error.
		got := ""
		if _, err := LoadFile(write(t, c.body)); err != nil {
			got = err.Error()
		}
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("%s: problems %q, want %q", c.name, got, c.want)
		}
	}
}

func TestMCPConfigExpandsHome(t *testing.T) {
	j := &Job{MCPServers: map[string]MCPServer{"pw": {Command: "~/bin/npx", Args: []string{"--out", "~/x"}, Env: map[string]string{"P": "~/p"}}}}
	srv := j.MCPConfig()["mcpServers"].(map[string]any)["pw"].(map[string]any)
	if strings.HasPrefix(srv["command"].(string), "~") || strings.HasPrefix(srv["args"].([]string)[1], "~") ||
		strings.HasPrefix(srv["env"].(map[string]string)["P"], "~") || srv["type"] != "stdio" {
		t.Errorf("config not expanded: %v", srv)
	}
}

func TestMCPServerOf(t *testing.T) {
	for in, want := range map[string]string{"mcp__pw__browser_click": "pw", "mcp__claude_ai_Slack__send": "claude_ai_Slack", "pw.click": "pw"} {
		if got := MCPServerOf(in); got != want {
			t.Errorf("MCPServerOf(%q) = %q, want %q", in, got, want)
		}
	}
}
