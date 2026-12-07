package gate

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// testdata/kit-cases.json comes from the TypeScript kit (testdata/kit-cases.ts). The Go
// validator must give the kit's verdict, and the same message, on each case.
func TestSchemaAgreesWithTheKit(t *testing.T) {
	b, err := os.ReadFile("testdata/kit-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var f struct {
		Schemas map[string]json.RawMessage
		Cases   []struct {
			Schema string
			Value  json.RawMessage
			Error  *string
		}
	}
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	schemas := map[string]*Schema{}
	for name, raw := range f.Schemas {
		if schemas[name], err = ParseSchema(raw); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	for i, c := range f.Cases {
		err := schemas[c.Schema].Validate(c.Value, "v")
		switch {
		case c.Error == nil && err != nil:
			t.Errorf("case %d (%s %s): the kit accepts it, Go says %v", i, c.Schema, c.Value, err)
		case c.Error != nil && err == nil:
			t.Errorf("case %d (%s %s): the kit says %q, Go accepts it", i, c.Schema, c.Value, *c.Error)
		case c.Error != nil && err.Error() != *c.Error:
			t.Errorf("case %d (%s %s):\n kit: %s\n  go: %s", i, c.Schema, c.Value, *c.Error, err)
		}
	}
}

func TestSchemaRefusesWhatTheSubsetLacks(t *testing.T) {
	for _, c := range []struct{ schema, want string }{
		{`{"type":"string","pattern":"^a"}`, "pattern is not in the schema subset"},
		{`{"$ref":"#/x"}`, "$ref is not in the schema subset"},
		{`{"type":"object","properties":{"a":{"type":"string","minLength":1}}}`, "a: minLength is not in the schema subset"},
		{`{"type":"date"}`, `unknown type "date"`},
		{`{"type":"string","format":"uri"}`, `the only format is "file"`},
		{`{"type":"object","required":["x"]}`, "required names x, which is not a property"},
		{`{"oneOf":[{"type":"object","properties":{"k":{"type":"string"}}}]}`, "a variant needs a property with a const"},
		{`{"oneOf":[{"type":"object","properties":{"k":{"const":"a"}}}]}`, "the tag k must be required"},
		{`{"oneOf":[{"type":"object","properties":{"k":{"const":"a"}},"required":["k"]},{"type":"object","properties":{"j":{"const":"b"}},"required":["j"]}]}`, "the tag is j, not k"},
		{`{"oneOf":[]}`, "oneOf needs at least one variant"},
		{`{"type":"object","oneOf":[{"type":"object","properties":{"k":{"const":"a"}},"required":["k"]}]}`, "oneOf cannot have type"},
		{`{"enum":[{"a":1}]}`, "only strings, numbers, and null"},
		{`{"type":"string","type":"integer"}`, "type appears twice"},
		{`[]`, "expected an object"},
	} {
		_, err := ParseSchema([]byte(c.schema))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", c.schema, err, c.want)
		}
	}
}

func TestSchemaKeepsTheDeclaredOrder(t *testing.T) {
	s, err := ParseSchema([]byte(`{"type":"object","properties":{"zeta":{"type":"string"},"alpha":{"type":"string"},"mid":{"type":"integer"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range s.Props {
		names = append(names, p.Name)
	}
	if strings.Join(names, ",") != "zeta,alpha,mid" {
		t.Fatalf("order = %v", names)
	}
}

func TestSchemaAcceptsContextOnAFileFieldOnly(t *testing.T) {
	if _, err := ParseSchema([]byte(`{"type":"object","properties":{"task":{"type":"string","format":"file","context":true}}}`)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ schema, want string }{
		{`{"type":"string","context":true}`, `context needs format "file"`},
		{`{"type":"object","properties":{"a":{"type":"integer","context":true}}}`, `a: context needs format "file"`},
		{`{"type":"string","format":"file","context":"yes"}`, "expected true or false"},
		{`{"type":"string","format":"file","context":true,"context":true}`, "context appears twice"},
	} {
		_, err := ParseSchema([]byte(c.schema))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err %v, want %q", c.schema, err, c.want)
		}
	}
}

func TestContextFilesKeepTheDeclaredOrder(t *testing.T) {
	s, err := ParseSchema([]byte(`{"type":"object","properties":{
		"zeta":{"type":"string","format":"file","context":true},
		"wt":{"type":"string","format":"file"},
		"logs":{"type":"object","properties":{"ci":{"type":"string","format":"file","context":true}}},
		"alpha":{"type":["string","null"],"format":"file","context":true},
		"name":{"type":"string"}}}`))
	if err != nil {
		t.Fatal(err)
	}
	got := s.ContextFiles([]byte(`{"alpha":"a.md","name":"n","logs":{"ci":"ci.log"},"wt":"wt","zeta":"z.md"}`))
	if strings.Join(got, ",") != "zeta,logs.ci,alpha" {
		t.Fatalf("context files = %v", got)
	}
	// A field that the value lacks, or holds as null, is not a context file.
	got = s.ContextFiles([]byte(`{"zeta":"z.md","wt":"wt","alpha":null}`))
	if strings.Join(got, ",") != "zeta" {
		t.Fatalf("context files = %v", got)
	}
	// A schema with no context keyword gives none.
	plain, _ := ParseSchema([]byte(`{"type":"object","properties":{"diff":{"type":"string","format":"file"}}}`))
	if got := plain.ContextFiles([]byte(`{"diff":"d"}`)); len(got) != 0 {
		t.Fatalf("context files = %v", got)
	}
}

func TestSchemaFindsFileFields(t *testing.T) {
	s, err := ParseSchema([]byte(`{"type":"object","properties":{"diff":{"type":"string","format":"file"},"wt":{"type":"string"},
		"logs":{"type":"object","properties":{"ci":{"type":"string","format":"file"}}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if !s.HasFile() {
		t.Fatal("HasFile = false")
	}
	got := s.Files([]byte(`{"diff":"diff.patch","wt":"/x/wt","logs":{"ci":"ci.log"}}`))
	if len(got) != 2 || got["diff"] != "diff.patch" || got["logs.ci"] != "ci.log" {
		t.Fatalf("files = %v", got)
	}
}
