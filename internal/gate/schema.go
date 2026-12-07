package gate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Schema is one node of the closed JSON Schema subset that protocol 2 gates declare their
// types in. The subset: type (one name, or a list with "null"), properties, required,
// additionalProperties (false or a schema), items, enum, const, oneOf, format ("file"),
// context (true, on a file field only), and description. ParseSchema refuses every other
// keyword.
type Schema struct {
	Types       []string // "string", "integer", "number", "boolean", "null", "object", "array"
	Props       []Prop   // in the declared order
	Required    []string
	Extra       *Schema // additionalProperties as a schema; nil with Closed means false
	Closed      bool    // additionalProperties: false
	Items       *Schema
	Enum        []any // strings, numbers, and nil
	Const       *string
	OneOf       []*Schema
	Format      string
	Description string
	// Context marks a file field whose text the run gets in its first message.
	Context bool
}

// Prop is one declared property.
type Prop struct {
	Name   string
	Schema *Schema
}

var schemaTypes = []string{"string", "integer", "number", "boolean", "null", "object", "array"}

// ParseSchema reads a schema and keeps the order of its properties.
func ParseSchema(b []byte) (*Schema, error) {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	s, err := parseNode(dec, "")
	if err != nil {
		return nil, err
	}
	if dec.More() {
		return nil, fmt.Errorf("schema: text after the schema")
	}
	return s, nil
}

func where(path string) string {
	if path == "" {
		return "the schema"
	}
	return path
}

func parseNode(dec *json.Decoder, path string) (*Schema, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("%s: %v", where(path), err)
	}
	if d, ok := tok.(json.Delim); !ok || d != '{' {
		return nil, fmt.Errorf("%s: expected an object", where(path))
	}
	s := &Schema{}
	seen := map[string]bool{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, err
		}
		k := kt.(string)
		if seen[k] {
			return nil, fmt.Errorf("%s: %s appears twice", where(path), k)
		}
		seen[k] = true
		at := path + "." + k
		if path == "" {
			at = k
		}
		switch k {
		case "type":
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return nil, err
			}
			var one string
			if json.Unmarshal(raw, &one) == nil {
				s.Types = []string{one}
			} else if err := json.Unmarshal(raw, &s.Types); err != nil || len(s.Types) == 0 {
				return nil, fmt.Errorf("%s: expected a type name or a list of them", at)
			}
			for _, t := range s.Types {
				if !slices.Contains(schemaTypes, t) {
					return nil, fmt.Errorf("%s: unknown type %q", at, t)
				}
			}
		case "properties":
			if t, err := dec.Token(); err != nil || t != json.Delim('{') {
				return nil, fmt.Errorf("%s: expected an object", at)
			}
			for dec.More() {
				nt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				name := nt.(string)
				for _, p := range s.Props {
					if p.Name == name {
						return nil, fmt.Errorf("%s: %s appears twice", at, name)
					}
				}
				ps, err := parseNode(dec, path+propPath(name))
				if err != nil {
					return nil, err
				}
				s.Props = append(s.Props, Prop{name, ps})
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
		case "required":
			if err := dec.Decode(&s.Required); err != nil {
				return nil, fmt.Errorf("%s: expected a list of names", at)
			}
		case "additionalProperties":
			var raw json.RawMessage
			if err := dec.Decode(&raw); err != nil {
				return nil, err
			}
			if string(bytes.TrimSpace(raw)) == "false" {
				s.Closed = true
			} else if s.Extra, err = ParseSchema(raw); err != nil {
				return nil, fmt.Errorf("%s: expected false or a schema: %v", at, err)
			}
		case "items":
			if s.Items, err = parseNode(dec, path+"[]"); err != nil {
				return nil, err
			}
		case "enum":
			var vals []any
			if err := dec.Decode(&vals); err != nil || len(vals) == 0 {
				return nil, fmt.Errorf("%s: expected a list of values", at)
			}
			for _, v := range vals {
				switch v.(type) {
				case string, json.Number, nil:
				default:
					return nil, fmt.Errorf("%s: only strings, numbers, and null are allowed", at)
				}
			}
			s.Enum = vals
		case "const":
			var c string
			if err := dec.Decode(&c); err != nil {
				return nil, fmt.Errorf("%s: expected a string", at)
			}
			s.Const = &c
		case "oneOf":
			if t, err := dec.Token(); err != nil || t != json.Delim('[') {
				return nil, fmt.Errorf("%s: expected a list", at)
			}
			for dec.More() {
				v, err := parseNode(dec, fmt.Sprintf("%s[%d]", at, len(s.OneOf)))
				if err != nil {
					return nil, err
				}
				s.OneOf = append(s.OneOf, v)
			}
			if _, err := dec.Token(); err != nil {
				return nil, err
			}
			if len(s.OneOf) == 0 {
				return nil, fmt.Errorf("%s: oneOf needs at least one variant", at)
			}
		case "format":
			if err := dec.Decode(&s.Format); err != nil || s.Format != "file" {
				return nil, fmt.Errorf(`%s: the only format is "file"`, at)
			}
		case "context":
			if err := dec.Decode(&s.Context); err != nil {
				return nil, fmt.Errorf("%s: expected true or false", at)
			}
		case "description":
			if err := dec.Decode(&s.Description); err != nil {
				return nil, fmt.Errorf("%s: expected a string", at)
			}
		default:
			return nil, fmt.Errorf("%s: %s is not in the schema subset that cue supports", where(path), k)
		}
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return s, s.check(path)
}

// check refuses combinations that the subset does not define.
func (s *Schema) check(path string) error {
	if s.Context && s.Format != "file" {
		return fmt.Errorf(`%s: context needs format "file"`, where(path))
	}
	for _, r := range s.Required {
		if s.prop(r) == nil {
			return fmt.Errorf("%s: required names %s, which is not a property", where(path), r)
		}
	}
	if len(s.OneOf) > 0 {
		if len(s.Types) > 0 || len(s.Props) > 0 {
			return fmt.Errorf("%s: oneOf cannot have type or properties next to it", where(path))
		}
		tag := ""
		for i, v := range s.OneOf {
			if len(v.Types) == 1 && v.Types[0] == "null" && len(v.Props) == 0 {
				continue
			}
			t, err := v.tagName()
			if err != nil {
				return fmt.Errorf("%s.oneOf[%d]: %v", where(path), i, err)
			}
			if tag != "" && t != tag {
				return fmt.Errorf("%s.oneOf[%d]: the tag is %s, not %s", where(path), i, t, tag)
			}
			tag = t
		}
		if tag == "" {
			return fmt.Errorf("%s: oneOf needs a variant with a const tag", where(path))
		}
	}
	return nil
}

// tagName returns the property of a oneOf variant that holds a const.
func (s *Schema) tagName() (string, error) {
	if !slices.Contains(s.Types, "object") {
		return "", fmt.Errorf("a variant must be an object")
	}
	for _, p := range s.Props {
		if p.Schema.Const != nil {
			if !slices.Contains(s.Required, p.Name) {
				return "", fmt.Errorf("the tag %s must be required", p.Name)
			}
			return p.Name, nil
		}
	}
	return "", fmt.Errorf("a variant needs a property with a const")
}

func (s *Schema) prop(name string) *Schema {
	for _, p := range s.Props {
		if p.Name == name {
			return p.Schema
		}
	}
	return nil
}

var identRE = func(s string) bool {
	for i, r := range s {
		if !(r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9') {
			return false
		}
	}
	return s != ""
}

func propPath(name string) string {
	if identRE(name) {
		return "." + name
	}
	return "[" + strconv.Quote(name) + "]"
}

// Validate checks a JSON value against the schema. The error names the path, as the
// kit does: "items[0].data.kind: expected "review" | "rereview", got "revew"".
func (s *Schema) Validate(b []byte, path string) error {
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return fmt.Errorf("%s: not JSON: %v", path, err)
	}
	return s.validate(v, path)
}

func got(v any) string {
	b, _ := json.Marshal(v)
	if v == nil {
		return "null"
	}
	if len(b) > 40 {
		return string(b[:40]) + "…"
	}
	return string(b)
}

func kindOf(v any) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "boolean"
	case json.Number:
		if _, err := x.Int64(); err == nil && !strings.ContainsAny(x.String(), ".eE") {
			return "integer"
		}
		if f, err := x.Float64(); err == nil && f == math.Trunc(f) && !math.IsInf(f, 0) {
			return "integer"
		}
		return "number"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	}
	return "unknown"
}

var expected = map[string]string{
	"string": "a string", "integer": "an integer", "number": "a number", "boolean": "true or false",
	"null": "null", "object": "an object", "array": "an array",
}

func (s *Schema) validate(v any, path string) error {
	if len(s.OneOf) > 0 {
		return s.validateOneOf(v, path)
	}
	k := kindOf(v)
	if len(s.Types) > 0 {
		ok := false
		for _, t := range s.Types {
			if t == k || t == "number" && k == "integer" {
				ok = true
			}
		}
		if !ok {
			var names []string
			for _, t := range s.Types {
				names = append(names, expected[t])
			}
			if s.Format == "file" {
				names = []string{"a file path"}
			}
			return fmt.Errorf("%s: expected %s, got %s", path, strings.Join(names, " or "), got(v))
		}
	}
	if k == "null" {
		if s.Enum != nil && !slices.Contains(s.Enum, any(nil)) {
			return fmt.Errorf("%s: expected %s, got null", path, enumText(s.Enum))
		}
		return nil
	}
	if s.Enum != nil {
		match := false
		for _, e := range s.Enum {
			if n, ok := e.(json.Number); ok {
				if x, ok := v.(json.Number); ok && x.String() == n.String() {
					match = true
				}
			} else if e == v {
				match = true
			}
		}
		if !match {
			return fmt.Errorf("%s: expected %s, got %s", path, enumText(s.Enum), got(v))
		}
	}
	if s.Const != nil && v != *s.Const {
		return fmt.Errorf("%s: expected %q, got %s", path, *s.Const, got(v))
	}
	if s.Format == "file" {
		f := v.(string)
		if f == "" || strings.HasPrefix(f, "/") || slices.Contains(strings.Split(f, "/"), "..") {
			return fmt.Errorf("%s: expected a path inside the item folder, got %s", path, got(v))
		}
	}
	switch x := v.(type) {
	case []any:
		if s.Items != nil {
			for i, e := range x {
				if err := s.Items.validate(e, fmt.Sprintf("%s[%d]", path, i)); err != nil {
					return err
				}
			}
		}
	case map[string]any:
		return s.validateObject(x, path, "")
	}
	return nil
}

func (s *Schema) validateObject(o map[string]any, path, skip string) error {
	keys := make([]string, 0, len(o))
	for k := range o {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if k == skip {
			continue
		}
		p := s.prop(k)
		switch {
		case p != nil:
		case s.Extra != nil:
			if err := s.Extra.validate(o[k], path+"["+strconv.Quote(k)+"]"); err != nil {
				return err
			}
		case s.Closed:
			return fmt.Errorf("%s%s: not declared", path, propPath(k))
		}
	}
	for _, p := range s.Props {
		x, ok := o[p.Name]
		if !ok {
			if slices.Contains(s.Required, p.Name) {
				return fmt.Errorf("%s%s: required, got nothing", path, propPath(p.Name))
			}
			continue
		}
		if err := p.Schema.validate(x, path+propPath(p.Name)); err != nil {
			return err
		}
	}
	return nil
}

func (s *Schema) validateOneOf(v any, path string) error {
	if v == nil {
		for _, o := range s.OneOf {
			if len(o.Types) == 1 && o.Types[0] == "null" {
				return nil
			}
		}
	}
	tag, names, variants := "", []string{}, map[string]*Schema{}
	for _, o := range s.OneOf {
		t, err := o.tagName()
		if err != nil {
			continue
		}
		tag = t
		c := *o.prop(t).Const
		names = append(names, strconv.Quote(c))
		variants[c] = o
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return fmt.Errorf("%s: expected an object, got %s", path, got(v))
	}
	raw, present := obj[tag]
	n, _ := raw.(string)
	o, ok := variants[n]
	if !ok {
		g := "nothing"
		if present {
			g = got(raw)
		}
		return fmt.Errorf("%s.%s: expected %s, got %s", path, tag, strings.Join(names, " | "), g)
	}
	return o.validateObject(obj, path, "")
}

// enumText lists the values that are not null, as the kit does.
func enumText(vals []any) string {
	var parts []string
	for _, e := range vals {
		if e != nil {
			parts = append(parts, got(e))
		}
	}
	return strings.Join(parts, " | ")
}

// Files returns the paths of the format "file" fields of a value, by field path, for the
// field table and the check of a prepare result.
func (s *Schema) Files(b []byte) map[string]string {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return nil
	}
	out := map[string]string{}
	s.files(v, "", out)
	return out
}

func (s *Schema) files(v any, path string, out map[string]string) {
	if s.Format == "file" {
		if f, ok := v.(string); ok {
			out[strings.TrimPrefix(path, ".")] = f
		}
		return
	}
	o, ok := v.(map[string]any)
	if !ok {
		return
	}
	props := s.Props
	if len(s.OneOf) > 0 {
		for _, variant := range s.OneOf {
			if t, err := variant.tagName(); err == nil && o[t] == *variant.prop(t).Const {
				props = variant.Props
			}
		}
	}
	for _, p := range props {
		if x, ok := o[p.Name]; ok {
			p.Schema.files(x, path+propPath(p.Name), out)
		}
	}
}

// ContextFiles returns the field paths of the format "file" fields that the schema marks
// as context and that the value holds, in the declared order. The paths are the keys of
// Files.
func (s *Schema) ContextFiles(b []byte) []string {
	var v any
	if json.Unmarshal(b, &v) != nil {
		return nil
	}
	var out []string
	s.contextFiles(v, "", &out)
	return out
}

func (s *Schema) contextFiles(v any, path string, out *[]string) {
	if s.Format == "file" {
		if _, ok := v.(string); ok && s.Context {
			*out = append(*out, strings.TrimPrefix(path, "."))
		}
		return
	}
	o, ok := v.(map[string]any)
	if !ok {
		return
	}
	props := s.Props
	if len(s.OneOf) > 0 {
		for _, variant := range s.OneOf {
			if t, err := variant.tagName(); err == nil && o[t] == *variant.prop(t).Const {
				props = variant.Props
			}
		}
	}
	for _, p := range props {
		if x, ok := o[p.Name]; ok {
			p.Schema.contextFiles(x, path+propPath(p.Name), out)
		}
	}
}

// HasFile reports whether the schema declares a format "file" field anywhere.
func (s *Schema) HasFile() bool {
	if s == nil {
		return false
	}
	if s.Format == "file" || s.Items.HasFile() || s.Extra.HasFile() {
		return true
	}
	for _, p := range s.Props {
		if p.Schema.HasFile() {
			return true
		}
	}
	for _, o := range s.OneOf {
		if o.HasFile() {
			return true
		}
	}
	return false
}
