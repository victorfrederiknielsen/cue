package gate

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

// MaxFieldTable is the most text the field table adds to a run's system prompt.
const MaxFieldTable = 4 << 10

// FieldTable describes a gate's item types for the skill: the fields of "data" in the
// declared order, with their types and .doc() text, one table for each variant of a
// union (the fields that all variants share come first), and the fields of "prepared".
func FieldTable(t *Types) string {
	if t == nil || t.Data == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("Item fields, from the gate's types. Each item in the input file has \"data\" with these fields:\n")
	if len(t.Data.OneOf) > 0 {
		writeUnion(&b, t.Data)
	} else {
		writeTable(&b, rows("data", t.Data))
	}
	if t.Prepared != nil {
		b.WriteString("\nBefore the run, the gate prepared each item. Its \"prepared\" has these fields:\n")
		writeTable(&b, rows("prepared", t.Prepared))
		if t.Prepared.HasFile() {
			b.WriteString("A file field holds a path in the item folder; \"files\" gives the same file as an absolute path.\n")
		}
	}
	if t.Has("prepare") || t.Has("ended") {
		b.WriteString("Each item's \"dir\" is its folder. Read it as you need. Write your own files only to <dir>/out/.\n")
	}
	s := store.Clean(b.String())
	if len(s) > MaxFieldTable {
		cut := strings.LastIndex(s[:MaxFieldTable], "\n")
		s = s[:cut+1] + "(the table is longer; the rest is left out)\n"
	}
	return s
}

// Kind is one item kind of a gate: the const of the tag, and the description of its variant.
type Kind struct {
	Name string
	Doc  string
}

// Kinds returns the item kinds of a gate in the order of its source. A gate with no union,
// and a gate with one kind, give none: one kind is the job itself.
func Kinds(t *Types) []Kind {
	if t == nil || t.Data == nil {
		return nil
	}
	var out []Kind
	for _, v := range t.Data.OneOf {
		tag, err := v.tagName()
		if err != nil {
			continue
		}
		out = append(out, Kind{Name: *v.prop(tag).Const, Doc: v.Description})
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

type row struct{ field, typ, doc string }

func writeTable(b *strings.Builder, rs []row) {
	b.WriteString("| field | type | meaning |\n|---|---|---|\n")
	for _, r := range rs {
		fmt.Fprintf(b, "| %s | %s | %s |\n", r.field, r.typ, cell(r.doc))
	}
}

func cell(s string) string {
	return strings.NewReplacer("|", "\\|", "\n", " ").Replace(s)
}

func writeUnion(b *strings.Builder, s *Schema) {
	tag := ""
	var variants []*Schema
	for _, v := range s.OneOf {
		if t, err := v.tagName(); err == nil {
			tag = t
			variants = append(variants, v)
		}
	}
	// A field is shared when every variant declares it with the same type.
	var shared []row
	if len(variants) > 0 {
		for _, r := range rows("data", variants[0]) {
			if r.field == "data."+tag {
				continue
			}
			all := true
			for _, v := range variants[1:] {
				if !slices.ContainsFunc(rows("data", v), func(o row) bool { return o.field == r.field && o.typ == r.typ }) {
					all = false
				}
			}
			if all {
				shared = append(shared, r)
			}
		}
	}
	var names []string
	for _, v := range variants {
		names = append(names, fmt.Sprintf("%q", *v.prop(tag).Const))
	}
	fmt.Fprintf(b, "data.%s tells the kinds apart: %s.\n", tag, strings.Join(names, ", "))
	if len(shared) > 0 {
		b.WriteString("Every kind has:\n")
		writeTable(b, shared)
	}
	for _, v := range variants {
		heading := fmt.Sprintf("When data.%s is %q", tag, *v.prop(tag).Const)
		if v.Description != "" {
			heading += " (" + v.Description + ")"
		}
		var own []row
		for _, r := range rows("data", v) {
			if r.field != "data."+tag && !slices.ContainsFunc(shared, func(o row) bool { return o.field == r.field }) {
				own = append(own, r)
			}
		}
		if len(own) == 0 {
			fmt.Fprintf(b, "%s: no other fields.\n", heading)
			continue
		}
		b.WriteString(heading + ":\n")
		writeTable(b, own)
	}
}

// rows flattens an object type into one row per field, nested objects with dots.
func rows(prefix string, s *Schema) []row {
	var out []row
	for _, p := range s.Props {
		name := prefix + propPath(p.Name)
		typ := typeText(p.Schema)
		if !slices.Contains(s.Required, p.Name) {
			typ += ", optional"
		}
		if len(p.Schema.Props) > 0 && len(p.Schema.OneOf) == 0 {
			out = append(out, row{name, typ, p.Schema.Description})
			out = append(out, rows(name, p.Schema)...)
			continue
		}
		out = append(out, row{name, typ, p.Schema.Description})
	}
	return out
}

func typeText(s *Schema) string {
	if s.Format == "file" {
		return "file"
	}
	if s.Const != nil {
		return fmt.Sprintf("%q", *s.Const)
	}
	if len(s.OneOf) > 0 {
		return "one of several kinds"
	}
	nullable := slices.Contains(s.Types, "null")
	var t string
	switch {
	case s.Enum != nil:
		var vs []string
		for _, e := range s.Enum {
			if e != nil {
				b, _ := json.Marshal(e)
				vs = append(vs, string(b))
			}
		}
		t = strings.Join(vs, " or ")
	case slices.Contains(s.Types, "array"):
		t = "list"
		if s.Items != nil {
			t = "list of " + typeText(s.Items)
		}
	case slices.Contains(s.Types, "object") && s.Extra != nil:
		t = "map of " + typeText(s.Extra)
	default:
		var ts []string
		for _, x := range s.Types {
			if x != "null" {
				ts = append(ts, x)
			}
		}
		t = strings.Join(ts, " or ")
	}
	if nullable {
		t += " or null"
	}
	return t
}

// CachedTypes returns a job's types from the last Describe, without running the gate.
func CachedTypes(name string) *Types {
	if e, ok := describeCache.Load(name); ok {
		return e.(describeEntry).types
	}
	return nil
}
