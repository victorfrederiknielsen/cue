package daemon

import (
	"sort"

	"github.com/victorfrederiknielsen/cue/internal/store"
)

// withCounters gives each item that has a scope the counters of that scope, by name, with the
// limit from the item's job file. The items change in place.
func (d *Daemon) withCounters(items []store.Item) {
	byJob := map[string]map[string]map[string]int{}
	for i := range items {
		it := &items[i]
		if it.Scope == "" {
			continue
		}
		all, ok := byJob[it.Job]
		if !ok {
			all, _ = d.Store.Counters(it.Job)
			byJob[it.Job] = all
		}
		var limits map[string]int
		if j, ok := d.Job(it.Job); ok {
			limits = j.Limit.Counters
		}
		var names []string
		for name := range all[it.Scope] {
			names = append(names, name)
		}
		sort.Strings(names)
		it.Counters = nil
		for _, name := range names {
			it.Counters = append(it.Counters, store.ItemCounter{Name: name, Value: all[it.Scope][name], Limit: limits[name]})
		}
	}
}
