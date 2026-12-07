package settings

import (
	"errors"
	"fmt"
	"math"
	"sort"

	"gopkg.in/yaml.v3"

	"github.com/victorfrederiknielsen/cue/internal/job"
)

// listEdit makes the edit of a list. A list with no entry is a clear.
func listEdit(path []string, entries []string) edit {
	if len(entries) == 0 {
		return edit{path: path, clear: true}
	}
	return edit{path: path, node: ListNode(entries), list: entries}
}

// serversNode makes the mapping of the servers. A server whose command and arguments are those of
// the old job keeps its env. A changed server has none: the form has no input for it.
func serversNode(servers []Server, old *job.Job) (*yaml.Node, error) {
	seen := map[string]bool{}
	var keys []string
	var vals []*yaml.Node
	for _, s := range servers {
		if s.Name == "" || s.Command == "" {
			return nil, errors.New("type name command arg…")
		}
		if seen[s.Name] {
			return nil, fmt.Errorf("mcp_servers.%s is in the list twice", s.Name)
		}
		seen[s.Name] = true
		env := s.Env
		if o, ok := old.MCPServers[s.Name]; ok && o.Command == s.Command && equalStrings(o.Args, s.Args) {
			env = o.Env
		}
		ks := []string{"command"}
		vs := []*yaml.Node{strNode(s.Command)}
		if len(s.Args) > 0 {
			ks, vs = append(ks, "args"), append(vs, ListNode(s.Args))
		}
		if len(env) > 0 {
			names := make([]string, 0, len(env))
			for k := range env {
				names = append(names, k)
			}
			sort.Strings(names)
			var evs []*yaml.Node
			for _, k := range names {
				evs = append(evs, strNode(env[k]))
			}
			ks, vs = append(ks, "env"), append(vs, MapNode(names, evs))
		}
		keys, vals = append(keys, s.Name), append(vals, MapNode(ks, vs))
	}
	return MapNode(keys, vals), nil
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// editsFor makes the edits of one change of a job row. old is the old job, for the env of a
// server. It checks the value again: a caller of Save need not have used Parse.
func editsFor(row Row, c Change, old *job.Job) ([]edit, error) {
	clear := c.Clear || c.Value.Clear
	switch row.Kind {
	case KindPolicy:
		if clear {
			return nil, errors.New("clear a policy list in the policy form, one list at a time")
		}
		for g := range c.Value.Lists {
			if !contains(row.Group, g) {
				return nil, fmt.Errorf("policy.%s is not a list that the app edits", g)
			}
		}
		var es []edit
		for _, g := range row.Group {
			list, ok := c.Value.Lists[g]
			if !ok {
				continue
			}
			entries, err := ParseList(list)
			if err != nil {
				return nil, err
			}
			es = append(es, listEdit([]string{"policy", g}, entries))
		}
		if len(es) == 0 {
			return nil, errors.New("no list changed")
		}
		return es, nil
	case KindList:
		if clear {
			return []edit{{path: row.Path(), clear: true}}, nil
		}
		entries, err := ParseList(c.Value.List)
		if err != nil {
			return nil, err
		}
		return []edit{listEdit(row.Path(), entries)}, nil
	case KindServers:
		if clear || len(c.Value.Servers) == 0 {
			return []edit{{path: row.Path(), clear: true}}, nil
		}
		n, err := serversNode(c.Value.Servers, old)
		if err != nil {
			return nil, err
		}
		return []edit{{path: row.Path(), node: n}}, nil
	}
	if clear {
		return []edit{{path: row.Path(), clear: true}}, nil
	}
	if c.Value.Scalar.text == "" {
		return nil, errors.New("no value")
	}
	if row.Kind == KindChoice || row.Kind == KindPath {
		s, ok := c.Value.Scalar.any.(string)
		if !ok {
			return nil, errors.New("type text")
		}
		if _, err := Parse(row, s); err != nil {
			return nil, err
		}
	}
	return []edit{{path: row.Path(), scalar: c.Value.Scalar}}, nil
}

func contains(l []string, s string) bool {
	for _, e := range l {
		if e == s {
			return true
		}
	}
	return false
}

// scalarFromAny makes a Scalar from a decoded value.
func scalarFromAny(v any) (Scalar, bool) {
	switch t := v.(type) {
	case string:
		s, err := StringScalar(t)
		return s, err == nil
	case int:
		return IntScalar(t), true
	case float64:
		s, err := FloatScalar(t)
		return s, err == nil
	}
	return Scalar{}, false
}

// oldList returns the list that the file or the source holds at path. A key that is not set is an
// empty list. ok is false for a value that is not a list of text.
func oldList(path []string, oldMap map[string]any, jts *JobTS) ([]string, bool) {
	if jts != nil {
		sp, err := sourcePath(path)
		if err != nil {
			return nil, false
		}
		lit, have := jts.Get(sp)
		switch {
		case !have:
			return nil, true
		case lit.Kind == StringList:
			return lit.List, true
		}
		return nil, false
	}
	v, _ := yamlAt(oldMap, path)
	return stringList(v)
}

// oldScalar returns the scalar that the file or the source holds at path. set is false when it
// does not set the key. ok is false for a value that is not a scalar.
func oldScalar(path []string, oldMap map[string]any, jts *JobTS) (s Scalar, set, ok bool) {
	if jts != nil {
		sp, err := sourcePath(path)
		if err != nil {
			return Scalar{}, false, false
		}
		lit, have := jts.Get(sp)
		switch {
		case !have:
			return Scalar{}, false, true
		case lit.Kind == String:
			s, ok = scalarFromAny(lit.Str)
			return s, true, ok
		case lit.Kind == Number:
			if lit.Num == math.Trunc(lit.Num) && math.Abs(lit.Num) < 1e9 {
				return IntScalar(int(lit.Num)), true, true
			}
			s, ok = scalarFromAny(lit.Num)
			return s, true, ok
		}
		return Scalar{}, true, false
	}
	v, found := yamlAt(oldMap, path)
	if !found || v == nil {
		return Scalar{}, false, true
	}
	s, ok = scalarFromAny(v)
	return s, true, ok
}

// undoChange builds the change that puts the old values back, from the old bytes. It returns nil
// when the old value cannot be written back as it was. The caller sets the hashes.
func undoChange(row Row, es []edit, oldMap map[string]any, jts *JobTS) *Change {
	u := &Change{Key: row.Key}
	switch row.Kind {
	case KindPolicy:
		u.Value.Lists = map[string][]string{}
		for _, e := range es {
			l, ok := oldList(e.path, oldMap, jts)
			if !ok {
				return nil
			}
			u.Value.Lists[e.path[len(e.path)-1]] = l
		}
	case KindList:
		l, ok := oldList(row.Path(), oldMap, jts)
		if !ok {
			return nil
		}
		if len(l) == 0 {
			u.Clear = true
		}
		u.Value.List = l
	case KindServers:
		v, _ := yamlAt(oldMap, row.Path())
		servers, ok := serversOf(v)
		if !ok {
			return nil
		}
		if len(servers) == 0 {
			u.Clear = true
		}
		u.Value.Servers = servers
	default:
		s, set, ok := oldScalar(row.Path(), oldMap, jts)
		if !ok {
			return nil
		}
		if !set {
			u.Clear = true
		}
		u.Value.Scalar = s
	}
	return u
}
