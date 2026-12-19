package plan

import (
	"fmt"
	"slices"
)

// Skip returns p without the pending items named in names, listing them in
// Skipped in plan order. Every name must match an item that is not ok. No
// names leaves p as it is.
func Skip(p Plan, names []string) (Plan, error) {
	if len(names) == 0 {
		return p, nil
	}
	for _, name := range names {
		if !slices.ContainsFunc(p.Items, func(it Item) bool { return it.Name == name && it.Status != StatusOK }) {
			return Plan{}, fmt.Errorf("--skip %q matches no pending item in the plan", name)
		}
	}
	items := []Item{}
	for _, it := range p.Items {
		if it.Status != StatusOK && slices.Contains(names, it.Name) {
			p.Skipped = append(p.Skipped, it.Name)
			continue
		}
		items = append(items, it)
	}
	p.Items = items
	return p, nil
}
