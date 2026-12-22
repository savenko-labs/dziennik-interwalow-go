package journal

import (
	"sort"
	"strings"
)

// Activity statistics for the Aktywności tab. Parent rows aggregate their
// descendant clusters (family rollup), computed in one pass over entries
// plus a single SplitRange sweep for allocated time.

// ClusterFamily returns the transitive descendant closure including self.
func ClusterFamily(state State, clusterID string) map[string]bool {
	children := map[string][]string{}
	for _, c := range state.Collections.Clusters {
		if c.ParentID != nil {
			children[*c.ParentID] = append(children[*c.ParentID], c.ID)
		}
	}
	family := map[string]bool{}
	pending := []string{clusterID}
	for len(pending) > 0 {
		id := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if family[id] {
			continue
		}
		family[id] = true
		pending = append(pending, children[id]...)
	}
	return family
}

// AreaNameForCluster walks to the root ancestor and returns its name.
func AreaNameForCluster(state State, clusterID string) string {
	byID := map[string]Cluster{}
	for _, c := range state.Collections.Clusters {
		byID[c.ID] = c
	}
	cur, ok := byID[clusterID]
	if !ok {
		return ""
	}
	seen := map[string]bool{}
	for cur.ParentID != nil && *cur.ParentID != "" && !seen[cur.ID] {
		seen[cur.ID] = true
		parent, ok := byID[*cur.ParentID]
		if !ok {
			break
		}
		cur = parent
	}
	return cur.Name
}

func assignmentByEntry(state State) map[string]*Assignment {
	rows := map[string]*Assignment{}
	for i := range state.Collections.Classifications {
		row := state.Collections.Classifications[i]
		cp := row
		rows[cp.ID] = &cp
	}
	return rows
}

func currentAssignmentFor(state State, rows map[string]*Assignment, e Entry) *Assignment {
	return currentAssignmentPtr(rows[e.ID], &e)
}

func mentionClusters(a *Assignment) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	for _, id := range a.ClusterIDs {
		add(id)
	}
	for _, s := range a.Segments {
		add(s.ClusterID)
	}
	return out
}

// ancestorsOf returns the cluster plus all ancestors (cycle-safe).
func ancestorsOf(state State, byID map[string]Cluster, id string) []string {
	out := []string{}
	seen := map[string]bool{}
	cur := id
	for cur != "" && !seen[cur] {
		seen[cur] = true
		out = append(out, cur)
		c, ok := byID[cur]
		if !ok || c.ParentID == nil {
			break
		}
		cur = *c.ParentID
	}
	return out
}

type ActivityRow struct {
	Cluster     Cluster
	Children    []string
	AllocatedMs float64
	Occurrences int
	Singles     int
	MedianMs    float64
	MeanMs      float64
	LastMs      float64
	Share       float64 // of total allocated time, 0..1
	SearchText  string  // lowercase haystack: name, aliases, entry titles/notes
}

type ActivityStatsResult struct {
	Rows               []ActivityRow
	TotalAllocatedMs   float64
	UnallocatedEntries int
	UnallocatedMs      float64
}

// ActivityStats computes per-cluster rows (family rollup) in one pass.
func ActivityStats(state State) ActivityStatsResult {
	byID := map[string]Cluster{}
	for _, c := range state.Collections.Clusters {
		byID[c.ID] = c
	}
	directAllocated := map[string]float64{}
	totalAllocated := 0.0
	if len(state.Entries) > 0 {
		first, last := state.Entries[0].Start, state.Entries[0].End
		for _, e := range state.Entries {
			if e.Start < first {
				first = e.Start
			}
			if e.End > last {
				last = e.End
			}
		}
		rng := SplitRange(state, first, last, last, nil)
		for _, p := range rng.Parts {
			if p.ClusterID != nil {
				directAllocated[*p.ClusterID] += p.To - p.From
				totalAllocated += p.To - p.From
			}
		}
	}

	type acc struct {
		occurrences int
		singles     int
		durations   []float64
		last        float64
		search      []string
	}
	accs := map[string]*acc{}
	get := func(id string) *acc {
		a, ok := accs[id]
		if !ok {
			a = &acc{}
			accs[id] = a
		}
		return a
	}
	rowsMap := assignmentByEntry(state)
	unallocEntries := 0
	unallocMs := 0.0
	for _, e := range state.Entries {
		a := currentAssignmentFor(state, rowsMap, e)
		// Unallocated mixed bucket: mixed AI without known part minutes,
		// or a mixed assignment without segments.
		mixedNoSplit := false
		if e.AI != nil && e.AI.Mixed {
			known := false
			for _, p := range e.AI.Parts {
				if p.Minutes != nil {
					known = true
					break
				}
			}
			if !known {
				mixedNoSplit = true
			}
		}
		if a != nil && a.Kind == "mixed" && len(a.Segments) == 0 {
			mixedNoSplit = true
		}
		if mixedNoSplit {
			unallocEntries++
			unallocMs += e.End - e.Start
		}
		if a == nil {
			continue
		}
		targets := []string{}
		seenTarget := map[string]bool{}
		for _, mid := range mentionClusters(a) {
			for _, anc := range ancestorsOf(state, byID, mid) {
				if !seenTarget[anc] {
					seenTarget[anc] = true
					targets = append(targets, anc)
				}
			}
		}
		text := AITitle(e) + " " + e.Note
		isSingle := a.Kind == "single" && len(a.ClusterIDs) > 0
		for _, tid := range targets {
			ac := get(tid)
			ac.occurrences++
			if isSingle {
				ac.singles++
				ac.durations = append(ac.durations, e.End-e.Start)
			}
			if e.End > ac.last {
				ac.last = e.End
			}
			if text != " " {
				ac.search = append(ac.search, text)
			}
		}
	}

	result := ActivityStatsResult{
		Rows:               []ActivityRow{},
		TotalAllocatedMs:   totalAllocated,
		UnallocatedEntries: unallocEntries,
		UnallocatedMs:      unallocMs,
	}
	for _, c := range state.Collections.Clusters {
		family := ClusterFamily(state, c.ID)
		allocated := 0.0
		for id := range family {
			allocated += directAllocated[id]
		}
		ac := accs[c.ID]
		row := ActivityRow{Cluster: c, AllocatedMs: allocated}
		if ac != nil {
			row.Occurrences = ac.occurrences
			row.Singles = ac.singles
			row.LastMs = ac.last
			if len(ac.durations) > 0 {
				sorted := append([]float64{}, ac.durations...)
				sort.Float64s(sorted)
				n := len(sorted)
				if n%2 == 1 {
					row.MedianMs = sorted[n/2]
				} else {
					row.MedianMs = (sorted[n/2-1] + sorted[n/2]) / 2
				}
				sum := 0.0
				for _, d := range sorted {
					sum += d
				}
				row.MeanMs = sum / float64(n)
			}
			row.SearchText = PLLower(c.Name + " " + strings.Join(c.Aliases, " ") + " " + strings.Join(ac.search, " "))
		} else {
			row.SearchText = PLLower(c.Name + " " + strings.Join(c.Aliases, " "))
		}
		if totalAllocated > 0 {
			row.Share = allocated / totalAllocated
		}
		for _, child := range state.Collections.Clusters {
			if child.ParentID != nil && *child.ParentID == c.ID {
				row.Children = append(row.Children, child.ID)
			}
		}
		result.Rows = append(result.Rows, row)
	}
	sort.SliceStable(result.Rows, func(i, j int) bool {
		if result.Rows[i].AllocatedMs != result.Rows[j].AllocatedMs {
			return result.Rows[i].AllocatedMs > result.Rows[j].AllocatedMs
		}
		return PLCompare(result.Rows[i].Cluster.Name, result.Rows[j].Cluster.Name) < 0
	})
	return result
}

// ActivityEntries returns entries mentioning the cluster family, newest
// first.
func ActivityEntries(state State, clusterID string) []Entry {
	family := ClusterFamily(state, clusterID)
	rows := assignmentByEntry(state)
	out := []Entry{}
	for _, e := range state.Entries {
		a := currentAssignmentFor(state, rows, e)
		if a == nil {
			continue
		}
		for _, mid := range mentionClusters(a) {
			if family[mid] {
				out = append(out, e)
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Start != out[j].Start {
			return out[i].Start > out[j].Start
		}
		return out[i].End > out[j].End
	})
	return out
}

type ActivityDay struct {
	Day         string
	Minutes     float64
	Achievement bool
}

// ActivityDailyMinutes returns per-day allocated minutes for the family
// over [fromDay, fromDay+days) plus achievement day flags.
func ActivityDailyMinutes(state State, clusterID, fromDay string, days int) []ActivityDay {
	out := make([]ActivityDay, days)
	family := ClusterFamily(state, clusterID)
	startBounds := make([]float64, days+1)
	for i := 0; i <= days; i++ {
		day, err := AddDays(fromDay, i)
		if err != nil {
			return out
		}
		b, _, err := DayBounds(state, day)
		if err != nil {
			return out
		}
		startBounds[i] = b
		dayName, _ := AddDays(fromDay, i)
		out[i].Day = dayName
	}
	if len(state.Entries) == 0 {
		return out
	}
	rng := SplitRange(state, startBounds[0], startBounds[days], startBounds[days], nil)
	for _, p := range rng.Parts {
		if p.ClusterID == nil || !family[*p.ClusterID] {
			continue
		}
		for i := 0; i < days; i++ {
			if p.From < startBounds[i+1] && p.To > startBounds[i] {
				lo := maxF(p.From, startBounds[i])
				hi := minF(p.To, startBounds[i+1])
				if hi > lo {
					out[i].Minutes += (hi - lo) / 60000
				}
			}
		}
	}
	rows := assignmentByEntry(state)
	for _, e := range state.Entries {
		if e.AI == nil || e.AI.Achievement == nil {
			continue
		}
		a := currentAssignmentFor(state, rows, e)
		if a == nil {
			continue
		}
		hit := false
		for _, mid := range mentionClusters(a) {
			if family[mid] {
				hit = true
				break
			}
		}
		if !hit {
			continue
		}
		for i := 0; i < days; i++ {
			if e.Start < startBounds[i+1] && e.End > startBounds[i] {
				out[i].Achievement = true
			}
		}
	}
	return out
}
