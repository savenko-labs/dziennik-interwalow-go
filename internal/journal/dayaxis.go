package journal

import (
	"errors"
	"math"
	"sort"
	"time"
)

// AxisRef identifies an entry active in an axis part; the running interval
// is {Running: true} (JS null in ids).
type AxisRef struct {
	Running bool
	ID      string
}

// AxisPart is one maximal interval of constant coverage on the day axis.
type AxisPart struct {
	From      float64
	To        float64
	Kind      string
	ClusterID *string
	IDs       []AxisRef
}

// AxisRange is the split of one day (js/day-axis.js AxisRange).
type AxisRange struct {
	Start   float64
	End     float64
	Covered float64
	Parts   []AxisPart
}

// DayKey is DayKeyOf without the error (valid zone assumed); it returns ""
// on error. Prefer DayKeyOf.
func DayKey(ts float64, zone string) string {
	k, _ := DayKeyOf(ts, zone)
	return k
}

func boundaryMS(day, zone string) (float64, error) {
	noonT, err := time.Parse(time.RFC3339, day+"T12:00:00Z")
	if err != nil {
		return 0, errors.New("Nieprawidłowa data.")
	}
	noon := float64(noonT.UnixMilli())
	lo := noon - 2*86400000
	hi := noon + 2*86400000
	for hi-lo > 1 {
		mid := float64(int64((lo + hi) / 2))
		key, err := DayKeyOf(mid, zone)
		if err != nil {
			return 0, err
		}
		if key < day {
			lo = mid
		} else {
			hi = mid
		}
	}
	return hi, nil
}

func nextDayStr(day string) (string, error) {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return "", errors.New("Nieprawidłowa data.")
	}
	return t.AddDate(0, 0, 1).Format("2006-01-02"), nil
}

// DaySegments splits the civil day `day` (YYYY-MM-DD in state.TimeZone)
// into coverage parts (js/day-axis.js daySegments). now/current describe
// the running interval.
func DaySegments(state State, day string, now float64, current *Running) (AxisRange, error) {
	zone := state.TimeZone
	start, err := boundaryMS(day, zone)
	if err != nil {
		return AxisRange{}, err
	}
	nextDay, err := nextDayStr(day)
	if err != nil {
		return AxisRange{}, err
	}
	end, err := boundaryMS(nextDay, zone)
	if err != nil {
		return AxisRange{}, err
	}
	return SplitRange(state, start, end, now, current), nil
}

// DaySegmentsCurrent is DaySegments with the state's own running interval.
func DaySegmentsCurrent(state State, day string, now float64) (AxisRange, error) {
	return DaySegments(state, day, now, state.Current)
}

type axisEdgeEvent struct {
	id   *string // nil means the running interval
	open bool
}

// SplitRange transliterates the internal splitRange() from js/day-axis.js
// over an arbitrary [start, end] window.
func SplitRange(state State, start, end, now float64, current *Running) AxisRange {
	decisions := map[string]*Assignment{}
	for i := range state.Collections.Classifications {
		row := state.Collections.Classifications[i]
		cp := row
		decisions[cp.ID] = &cp
	}
	valid := map[string]*Assignment{}
	edges := map[float64][]axisEdgeEvent{
		start: {},
		end:   {},
	}
	add := func(t float64, event axisEdgeEvent) {
		edges[t] = append(edges[t], event)
	}
	insert := func(id *string, from, to float64) {
		if from < start {
			from = start
		}
		if to > end {
			to = end
		}
		if from >= to {
			return
		}
		add(from, axisEdgeEvent{id: id, open: true})
		add(to, axisEdgeEvent{id: id, open: false})
	}

	for i := range state.Entries {
		entry := state.Entries[i]
		id := entry.ID
		insert(&id, entry.Start, entry.End)
		decision := currentAssignmentPtr(decisions[entry.ID], &entry)
		if decision == nil {
			continue
		}
		valid[entry.ID] = decision
		for _, seg := range decision.Segments {
			for _, edge := range []float64{seg.From, seg.To} {
				if start < edge && edge < end && entry.Start < edge && edge < entry.End {
					if _, exists := edges[edge]; !exists {
						edges[edge] = []axisEdgeEvent{}
					}
				}
			}
		}
	}
	if current != nil {
		insert(nil, current.Start, now)
	}

	times := make([]float64, 0, len(edges))
	for t := range edges {
		times = append(times, t)
	}
	sort.Float64s(times)

	parts := []AxisPart{}
	covered := 0.0
	// Ordered active set (JS Set preserves insertion order).
	activeOrder := []AxisRef{}
	activeSet := map[string]bool{} // key: "\x00run" or entry id
	keyOf := func(ref AxisRef) string {
		if ref.Running {
			return "\x00running"
		}
		return ref.ID
	}
	addActive := func(ref AxisRef) {
		k := keyOf(ref)
		if activeSet[k] {
			return
		}
		activeSet[k] = true
		activeOrder = append(activeOrder, ref)
	}
	removeActive := func(ref AxisRef) {
		k := keyOf(ref)
		if !activeSet[k] {
			return
		}
		delete(activeSet, k)
		for i, r := range activeOrder {
			if keyOf(r) == k {
				activeOrder = append(activeOrder[:i], activeOrder[i+1:]...)
				break
			}
		}
	}

	for i := 0; i < len(times)-1; i++ {
		from, to := times[i], times[i+1]
		for _, event := range edges[from] {
			ref := AxisRef{Running: event.id == nil}
			if event.id != nil {
				ref.ID = *event.id
			}
			if event.open {
				addActive(ref)
			} else {
				removeActive(ref)
			}
		}
		ids := make([]AxisRef, len(activeOrder))
		copy(ids, activeOrder)
		var decision *Assignment
		if len(ids) > 0 && !ids[0].Running {
			decision = valid[ids[0].ID]
		}
		kind := "gap"
		var clusterID *string
		if len(ids) > 0 {
			covered += to - from
			switch {
			case len(ids) > 1:
				kind = "overlap"
			case ids[0].Running:
				kind = "running"
			case decision != nil && decision.Kind == "single":
				kind = "cluster"
				if len(decision.ClusterIDs) > 0 {
					cid := decision.ClusterIDs[0]
					clusterID = &cid
				}
			case decision != nil && decision.Kind == "mixed":
				var segment *Segment
				for j := range decision.Segments {
					seg := decision.Segments[j]
					if seg.From <= from && to <= seg.To {
						segment = &seg
						break
					}
				}
				if segment != nil {
					kind = "cluster"
					cid := segment.ClusterID
					clusterID = &cid
				} else {
					kind = "mixed"
				}
			default:
				kind = "unknown"
			}
		}
		parts = append(parts, AxisPart{
			From: from, To: to, Kind: kind, ClusterID: clusterID, IDs: ids,
		})
	}
	return AxisRange{Start: start, End: end, Covered: covered, Parts: parts}
}

// ClusterProfile returns total milliseconds assigned to clusterID (with
// subclusters) and the ids of entries with a current assignment to the
// family (js/day-axis.js clusterProfile).
func ClusterProfile(state State, clusterID string) (float64, []string) {
	children := map[string][]string{}
	for _, c := range state.Collections.Clusters {
		if c.ParentID == nil {
			continue
		}
		children[*c.ParentID] = append(children[*c.ParentID], c.ID)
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
	if len(state.Entries) == 0 {
		return 0, []string{}
	}
	first := math.Inf(1)
	last := 0.0
	for _, e := range state.Entries {
		first = math.Min(first, e.Start)
		last = math.Max(last, e.End)
	}
	rng := SplitRange(state, first, last, last, nil)
	ms := 0.0
	for _, p := range rng.Parts {
		if p.ClusterID != nil && family[*p.ClusterID] {
			ms += p.To - p.From
		}
	}
	refs := map[string]*Assignment{}
	for i := range state.Collections.Classifications {
		row := state.Collections.Classifications[i]
		for _, cid := range row.ClusterIDs {
			if family[cid] {
				cp := row
				refs[cp.ID] = &cp
				break
			}
		}
	}
	ids := []string{}
	for i := range state.Entries {
		e := state.Entries[i]
		if currentAssignmentPtr(refs[e.ID], &e) != nil {
			ids = append(ids, e.ID)
		}
	}
	return ms, ids
}
