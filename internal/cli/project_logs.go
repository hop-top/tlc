package cli

import (
	"sort"

	"hop.top/tlc/internal/core"
)

// logsOldestFirst returns one task's log entries in ascending id order,
// the order they were written in. The input is not modified.
func logsOldestFirst(logs []*core.LogEntry) []*core.LogEntry {
	out := append([]*core.LogEntry(nil), logs...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// orderLogsForImport returns the file's log entries arranged so that
// inserting them one by one, with fresh ascending ids, reproduces each
// task's source order. Entries stay grouped by task, in order of first
// appearance. Within a task they sort by their original id when every
// entry has one (files written before the export order changed list them
// newest first), else by timestamp; both sorts are stable, so file order
// breaks ties. The input is not modified.
func orderLogsForImport(logs []*core.LogEntry) []*core.LogEntry {
	groups := map[string][]*core.LogEntry{}
	var order []string
	for _, e := range logs {
		if _, ok := groups[e.TaskID]; !ok {
			order = append(order, e.TaskID)
		}
		groups[e.TaskID] = append(groups[e.TaskID], e)
	}
	out := make([]*core.LogEntry, 0, len(logs))
	for _, id := range order {
		g := groups[id]
		byID := true
		for _, e := range g {
			if e.ID == 0 {
				byID = false
				break
			}
		}
		sort.SliceStable(g, func(i, j int) bool {
			if byID {
				return g[i].ID < g[j].ID
			}
			return g[i].Timestamp.Before(g[j].Timestamp)
		})
		out = append(out, g...)
	}
	return out
}
