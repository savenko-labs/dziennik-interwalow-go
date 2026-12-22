package journal

import "time"

// Shared allocation helpers for the analytics views. An entry's AI worth
// and parts decide how its time is sliced; anything without a known split
// stays unallocated instead of being invented.

// WorthSlice is one contiguous piece of an entry with one worth meaning.
type WorthSlice struct {
	From        float64
	To          float64
	Worth       string // ascii code, "" = unknown
	EntryID     string
	PartTitle   string
	Mixed       bool
	Unallocated bool // mixed remainder / unknown split
}

func entryWorth(ai *EntryAI) string {
	if ai == nil || ai.Worth == nil {
		return ""
	}
	return *ai.Worth
}

// EntrySlices cuts one entry, clipped to [clipStart, clipEnd], into worth
// slices. Mixed entries with known part minutes place the parts
// sequentially from the entry start; the rest is unallocated. Mixed
// entries without known minutes are one unallocated slice.
func EntrySlices(e Entry, clipStart, clipEnd float64) []WorthSlice {
	from := e.Start
	if clipStart > from {
		from = clipStart
	}
	to := e.End
	if clipEnd < to {
		to = clipEnd
	}
	if to <= from {
		return nil
	}
	ai := e.AI
	hasParts := ai != nil && len(ai.Parts) > 0
	mixed := ai != nil && (ai.Mixed || hasParts)
	if !mixed {
		return []WorthSlice{{From: from, To: to, Worth: entryWorth(ai), EntryID: e.ID}}
	}
	anyKnown := false
	for _, p := range ai.Parts {
		if p.Minutes != nil {
			anyKnown = true
			break
		}
	}
	if !anyKnown {
		return []WorthSlice{{From: from, To: to, EntryID: e.ID, Mixed: true, Unallocated: true}}
	}
	out := []WorthSlice{}
	cursor := e.Start
	push := func(seg WorthSlice) {
		seg.From = maxF(seg.From, clipStart)
		seg.To = minF(seg.To, clipEnd)
		if seg.To > seg.From {
			out = append(out, seg)
		}
	}
	for _, p := range ai.Parts {
		if p.Minutes == nil {
			continue
		}
		segStart := cursor
		cursor += *p.Minutes * 60000
		w := ""
		if p.Worth != nil {
			w = *p.Worth
		}
		push(WorthSlice{From: segStart, To: cursor, Worth: w, EntryID: e.ID, PartTitle: p.Title, Mixed: true})
	}
	if cursor < e.End {
		push(WorthSlice{From: cursor, To: e.End, EntryID: e.ID, Mixed: true, Unallocated: true})
	}
	return out
}

func maxF(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func minF(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

// SliceBucket maps a slice to its totals key.
func SliceBucket(s WorthSlice) string {
	if s.Mixed && s.Unallocated {
		return "mixed"
	}
	if s.Worth == "" {
		return "unknown"
	}
	return s.Worth
}

// WorthTotals sums allocated milliseconds per worth bucket over entries
// intersecting [from, to]. Buckets: worth codes plus "unknown" and
// "mixed" (unallocated mixed remainder).
func WorthTotals(state State, from, to float64) map[string]float64 {
	totals := map[string]float64{}
	for _, e := range state.Entries {
		if e.End <= from || e.Start >= to {
			continue
		}
		for _, s := range EntrySlices(e, from, to) {
			totals[SliceBucket(s)] += s.To - s.From
		}
	}
	return totals
}

// RecordedMs sums clipped entry durations in [from, to] (overlaps counted
// per entry, as recorded).
func RecordedMs(state State, from, to float64) float64 {
	total := 0.0
	for _, e := range state.Entries {
		lo := maxF(e.Start, from)
		hi := minF(e.End, to)
		if hi > lo {
			total += hi - lo
		}
	}
	return total
}

// DayBounds returns the civil [start, end) bounds of a YYYY-MM-DD day.
func DayBounds(state State, day string) (float64, float64, error) {
	start, err := boundaryMS(day, state.TimeZone)
	if err != nil {
		return 0, 0, err
	}
	next, err := nextDayStr(day)
	if err != nil {
		return 0, 0, err
	}
	end, err := boundaryMS(next, state.TimeZone)
	if err != nil {
		return 0, 0, err
	}
	return start, end, nil
}

// AddDays shifts a YYYY-MM-DD day by n days (may be negative).
func AddDays(day string, n int) (string, error) {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return "", err
	}
	return t.AddDate(0, 0, n).Format("2006-01-02"), nil
}

// SortedWorthKeys returns bucket keys in a stable display order: known
// worths in WorthValues order, then unknown, then mixed.
func SortedWorthKeys(totals map[string]float64) []string {
	keys := []string{}
	for _, w := range WorthValues {
		if _, ok := totals[w]; ok {
			keys = append(keys, w)
		}
	}
	for _, extra := range []string{"unknown", "mixed"} {
		if _, ok := totals[extra]; ok {
			keys = append(keys, extra)
		}
	}
	return keys
}
