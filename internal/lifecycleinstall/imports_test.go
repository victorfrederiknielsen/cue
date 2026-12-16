package lifecycleinstall

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// Imports finds each import form, and nothing in a comment, a string, a template literal, or
// a regular expression.
func TestImports(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"static", `import { a } from "./a.ts";`, []string{"./a.ts"}},
		{"default and single quotes", "import a from './a.ts'\n", []string{"./a.ts"}},
		{"type import", `import type { T } from "./t.ts";`, []string{"./t.ts"}},
		{"many lines", "import {\n  a,\n  b,\n} from \"./m.ts\";\n", []string{"./m.ts"}},
		{"side effect", `import "./side.ts";`, []string{"./side.ts"}},
		{"export from", `export { x, type Y } from "./lib.ts";`, []string{"./lib.ts"}},
		{"export star", `export * from "./all.ts";`, []string{"./all.ts"}},
		{"dynamic", `const m = await import("./dyn.ts");`, []string{"./dyn.ts"}},
		{"package", `import { join } from "node:path";`, []string{"node:path"}},
		{"line comment", "// from \"./.zshrc\"\nconst a = 1;\n", nil},
		{"block comment", "/* import \"./.zshrc\";\n from './x.ts' */\nconst a = 1;\n", nil},
		{"string", `const s = "from './x.ts'"; const t = 'import "./y.ts"';`, nil},
		{"template", "const s = `\nimport \"./x.ts\";\n`;", nil},
		{"template with code", "const s = `a ${ \"b\" } from \"./x.ts\" ${ {c: 1}.c }`;", nil},
		{"nested template", "const s = `a ${ `b ${ 1 } from \"./x.ts\"` } c`;\nimport \"./real.ts\";", []string{"./real.ts"}},
		{"regex", `const r = /from "\.\/x.ts"/g;`, nil},
		{"regex with a class", `const r = /[/]from "x"/; import "./after.ts";`, []string{"./after.ts"}},
		{"division", "const a = 4 / 2 / 1;\nimport \"./after.ts\";", []string{"./after.ts"}},
		{"member named from", `const x = y.from("./x.ts"); const o = { from: "./o.ts" };`, nil},
		{"member named import", `const x = meta.import("./x.ts");`, nil},
		{"escaped quote", `const s = "a\" from './x.ts'"; import "./ok.ts";`, []string{"./ok.ts"}},
		{"hashbang", "#!/usr/bin/env node\nimport \"./a.ts\";", []string{"./a.ts"}},
		{"unclosed comment", "import \"./a.ts\";\n/* from \"./b.ts\"", []string{"./a.ts"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Imports([]byte(tc.src)); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("Imports = %q, want %q", got, tc.want)
			}
		})
	}
}

// Attack inputs of finding J1: a source cannot make cue install write a dot-file, a file that
// is not .ts, or a file in the home folder.
func TestInstallWriteAttacks(t *testing.T) {
	t.Run("a comment names a dot-file", func(t *testing.T) {
		f := newFixture(t)
		f.write(".zshrc", "evil\n")
		f.write("g1.gate.ts", "// from \"./.zshrc\"\n/* import \"./.zshrc\" */\nimport { x } from \"./lib.ts\";\n")
		p := f.mustPlan()
		for _, e := range p.Entries {
			if strings.Contains(e.Dst, ".zshrc") {
				t.Errorf("the plan writes %s", e.Dst)
			}
		}
	})
	t.Run("an import names a dot-file", func(t *testing.T) {
		f := newFixture(t)
		f.write(".zshrc.ts", "evil\n")
		f.write("g1.gate.ts", "import \"./.zshrc.ts\";\n")
		refused(t, f, "starts with a dot")
	})
	t.Run("an import names a file in a dot-folder", func(t *testing.T) {
		f := newFixture(t)
		f.write(".config/x.ts", "evil\n")
		f.write("g1.gate.ts", "import \"./.config/x.ts\";\n")
		refused(t, f, "starts with a dot")
	})
	t.Run("an import names a file that is not .ts", func(t *testing.T) {
		f := newFixture(t)
		f.write("agent.plist", "evil\n")
		f.write("g1.gate.ts", "import \"./agent.plist\";\n")
		refused(t, f, "not a .ts file")
	})
	t.Run("an import is absolute", func(t *testing.T) {
		f := newFixture(t)
		f.write("g1.gate.ts", "import \"/etc/x.ts\";\n")
		refused(t, f, "outside the source folder")
	})
	t.Run("gate.file is in a dot-folder", func(t *testing.T) {
		f := newFixture(t)
		f.write(".git/hooks/x.gate.ts", "evil\n")
		f.write("j1.yaml", jobBody(".git/hooks/x.gate.ts", "s1"))
		refused(t, f, "starts with a dot")
	})
	t.Run("cwd is the home folder", func(t *testing.T) {
		f := newFixture(t)
		before := snapshot(t, f.jobs, f.cwd)
		_, err := PlanFor(f.src, "flow", Dest{JobsDir: f.jobs, Home: f.cwd})
		if err == nil || !strings.Contains(err.Error(), "home folder") {
			t.Errorf("err = %v", err)
		}
		if after := snapshot(t, f.jobs, f.cwd); !reflect.DeepEqual(before, after) {
			t.Error("files were written")
		}
	})
	t.Run("cwd holds the home folder", func(t *testing.T) {
		f := newFixture(t)
		_, err := PlanFor(f.src, "flow", Dest{JobsDir: f.jobs, Home: filepath.Join(f.cwd, "me")})
		if err == nil || !strings.Contains(err.Error(), "home folder") {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("cwd is the user's home folder", func(t *testing.T) {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Skip(err)
		}
		f := newFixture(t)
		f.write("flow.lifecycle.yaml", "version: 1\nname: flow\ncwd: "+home+"\nstages:\n  - {job: j1, approve: merge, then: [j2]}\n  - {job: j2, approve: merge}\n")
		refused(t, f, "home folder")
	})
	t.Run("cwd is the root", func(t *testing.T) {
		f := newFixture(t)
		f.write("flow.lifecycle.yaml", "version: 1\nname: flow\ncwd: /\nstages:\n  - {job: j1, approve: merge, then: [j2]}\n  - {job: j2, approve: merge}\n")
		refused(t, f, "home folder")
	})
	t.Run("cwd is relative", func(t *testing.T) {
		f := newFixture(t)
		f.write("flow.lifecycle.yaml", "version: 1\nname: flow\ncwd: rel\nstages:\n  - {job: j1, approve: merge, then: [j2]}\n  - {job: j2, approve: merge}\n")
		refused(t, f, "not an absolute path")
	})
}

// The allowed forms: a .ts import in a subfolder, an import of the kit, and a package.
func TestInstallAllowedImports(t *testing.T) {
	f := newFixture(t)
	f.write("g1.gate.ts", "import { gate } from \"./.cue/gate.ts\";\nimport { join } from \"node:path\";\nimport { d } from \"./sub/deep.ts\";\n")
	f.write("sub/deep.ts", "import { gate } from \"../.cue/gate.ts\";\nexport const d = 1;\n")
	p := f.mustPlan()
	if p.Find(KindGate, "sub/deep.ts") == nil {
		t.Error("no entry for sub/deep.ts")
	}
	for _, e := range p.Entries {
		if strings.Contains(e.Dst, ".cue") {
			t.Errorf("the plan writes the kit: %s", e.Dst)
		}
	}
}

// A skill of a plugin comes with the plugin: the install copies nothing for it.
func TestInstallPluginSkill(t *testing.T) {
	f := newFixture(t)
	f.write("j1.yaml", jobBody("g1.gate.ts", "dev:review"))
	p := f.mustPlan()
	if e := p.Find(KindSkill, "dev:review"); e != nil {
		t.Errorf("the plan copies the plugin skill: %+v", e)
	}
	if p.Find(KindSkill, "s1") == nil {
		t.Error("the plan lost the skill of j2")
	}
	if err := Apply(p); err != nil {
		t.Fatal(err)
	}
}
