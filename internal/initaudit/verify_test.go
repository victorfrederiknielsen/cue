package initaudit

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// snap writes files into a folder and returns a snapshot of them.
func snap(t *testing.T, files map[string]string) *Snapshot {
	t.Helper()
	s := &Snapshot{Dir: t.TempDir()}
	for p, body := range files {
		full := filepath.Join(s.Dir, p)
		os.MkdirAll(filepath.Dir(full), 0o755)
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		s.Files = append(s.Files, p)
	}
	sort.Strings(s.Files)
	return s
}

func TestVerifyCitations(t *testing.T) {
	s := snap(t, map[string]string{
		"server/wrangler.jsonc":    "{\n  \"name\": \"studio\",\n  \"routes\": [\"studio.example.app\"]\n}\n",
		"server/scripts/deploy.sh": "wrangler d1 migrations apply DB --remote\n",
	})
	ev := func(p string, line int, q string) string {
		return `"evidence":[{"path":"` + p + `","line":` + itoa(line) + `,"quote":"` + q + `"}]`
	}
	in := strings.Join([]string{
		`{"kind":"unit","unit":"studio",` + ev("server/wrangler.jsonc", 3, "studio.example.app") + `}`,
		`{"kind":"unit","unit":"ghost",` + ev("server/wrangler.jsonc", 2, "ghost") + `}`,
		`{"kind":"step","unit":"ghost","step":"deploy","state":"manual",` + ev("server/scripts/deploy.sh", 1, "--remote") + `}`,
		`{"kind":"step","unit":"studio","step":"deploy","state":"manual",` + ev("server/scripts/deploy.sh", 1, "--remote") + `}`,
		`{"kind":"step","unit":"studio","step":"check","state":"missing",` + ev("server/scripts/deploy.sh", 9, "x") + `}`,
		`{"kind":"existing","name":"secrets",` + ev(".env.production", 1, "X") + `}`,
		`{"kind":"existing","name":"escape",` + ev("../etc/hosts", 1, "localhost") + `}`,
		`{"kind":"idea",` + ev("server/scripts/deploy.sh", 1, strings.Repeat("a", MaxQuote+1)) + `}`,
	}, "\n") + "\n"
	c := NewChecker(s, nil)
	if err := c.Read(strings.NewReader(in)); err != nil {
		t.Fatal(err)
	}
	f := &c.F
	if len(f.Records) != 2 {
		t.Fatalf("want the studio unit and its deploy step, got %+v", f.Records)
	}
	want := []string{"does not hold the quote", "unit \"ghost\" was rejected", "has 1 lines", "not in the snapshot", "not a clean path", "longer than"}
	if len(f.Rejected) != len(want) {
		t.Fatalf("want %d rejected, got %+v", len(want), f.Rejected)
	}
	for i, w := range want {
		if !strings.Contains(f.Rejected[i].Reason, w) {
			t.Errorf("rejected %d: want %q, got %q", i, w, f.Rejected[i].Reason)
		}
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestScanProduction(t *testing.T) {
	s := snap(t, map[string]string{
		"package.json": `{"scripts": {
  "test": "vitest run",
  "typecheck:admin": "cd admin && npx wrangler types",
  "release": "npm run ship",
  "ship": "bash server/scripts/deploy.sh",
  "db:migrate": "wrangler d1 migrations apply DB --local",
  "build": "tsc && vite build"
}}`,
		"server/scripts/deploy.sh": "# deploys\nwrangler d1 migrations apply DB --remote\nwrangler deploy\n",
		"admin/test/setup.ts":      "import { execSync } from 'node:child_process'\nexecSync('npx wrangler d1 migrations apply DB --local')\n",
		"src/plain.ts":             "// talks about wrangler deploy, but starts nothing\nexport const x = 1\n",
		"Makefile":                 "push:\n\tgit push origin main\n",
	})
	got := map[string]Taint{}
	for _, tn := range ScanProduction(s) {
		key := tn.Path
		if tn.Script != "" {
			key += "#" + tn.Script
		} else {
			key += ":" + itoa(tn.Line)
		}
		got[key] = tn
	}
	want := map[string]struct {
		rule string
		prod bool
	}{
		"server/scripts/deploy.sh:2":   {"wrangler --remote", true},
		"server/scripts/deploy.sh:3":   {"wrangler deploy", true},
		"Makefile:2":                   {"git push", true},
		"admin/test/setup.ts:2":        {"npx", false},
		"package.json#typecheck:admin": {"npx", false},
		"package.json#ship":            {"wrangler --remote", true},
		"package.json#release":         {"wrangler --remote", true},
		"package.json#db:migrate":      {"wrangler", false},
	}
	for k, w := range want {
		tn, ok := got[k]
		if !ok {
			t.Errorf("want a taint at %s, got %+v", k, got)
			continue
		}
		if tn.Rule != w.rule || tn.Production != w.prod {
			t.Errorf("%s: want %s (production %v), got %s (production %v)", k, w.rule, w.prod, tn.Rule, tn.Production)
		}
	}
	for _, k := range []string{"package.json#test", "package.json#build", "src/plain.ts:1", "server/scripts/deploy.sh:1"} {
		if _, ok := got[k]; ok {
			t.Errorf("want no taint at %s", k)
		}
	}
	if got["package.json#release"].Via != "npm run ship" {
		t.Errorf("release: want via npm run ship, got %q", got["package.json#release"].Via)
	}
}
