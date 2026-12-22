package journal

import (
	"sort"
	"time"
)

// Day profile for the Dzień tab: worth totals, an hour-by-hour points
// chart, a worth axis (from AI parts) and the day's entries.

type HourPoints struct {
	Intensity    float64
	Novelty      float64
	Progress     float64
	HasIntensity bool
	HasNovelty   bool
	HasProgress  bool
}

func (h HourPoints) Value(metric string) (float64, bool) {
	switch metric {
	case "intensity":
		return h.Intensity, h.HasIntensity
	case "novelty":
		return h.Novelty, h.HasNovelty
	case "progress":
		return h.Progress, h.HasProgress
	}
	return 0, false
}

type DayProfile struct {
	Day            string
	Start          float64
	End            float64
	RecordedMs     float64
	WorthMs        map[string]float64
	DevImportantMs float64
	DistractionMs  float64
	CoveragePct    float64 // classified (known worth) share of recorded
	HasAI          bool
	Hours          [24]HourPoints
	Entries        []Entry // intersecting the day, start ascending
	HasAchievement bool
}

// DayProfileOf computes the profile of one civil day in the state zone.
func DayProfileOf(state State, day string, now float64) (DayProfile, error) {
	start, end, err := DayBounds(state, day)
	if err != nil {
		return DayProfile{}, err
	}
	prof := DayProfile{
		Day: day, Start: start, End: end,
		WorthMs: map[string]float64{}, Entries: []Entry{},
	}
	for _, e := range state.Entries {
		if e.End <= start || e.Start >= end {
			continue
		}
		prof.Entries = append(prof.Entries, e)
		lo := maxF(e.Start, start)
		hi := minF(e.End, end)
		prof.RecordedMs += hi - lo
		if e.AI != nil && !IsEmptyEntryAI(e.AI) {
			prof.HasAI = true
		}
		if e.AI != nil && e.AI.Achievement != nil {
			prof.HasAchievement = true
		}
		for _, s := range EntrySlices(e, start, end) {
			prof.WorthMs[SliceBucket(s)] += s.To - s.From
		}
	}
	sort.SliceStable(prof.Entries, func(i, j int) bool {
		if prof.Entries[i].Start != prof.Entries[j].Start {
			return prof.Entries[i].Start < prof.Entries[j].Start
		}
		return prof.Entries[i].End < prof.Entries[j].End
	})
	prof.DevImportantMs = prof.WorthMs["development"] + prof.WorthMs["important"]
	prof.DistractionMs = prof.WorthMs["distraction"]
	if prof.RecordedMs > 0 {
		classified := 0.0
		for _, w := range WorthValues {
			classified += prof.WorthMs[w]
		}
		prof.CoveragePct = classified * 100 / prof.RecordedMs
	}

	// Hourly points: duration-weighted averages over entries intersecting
	// each civil hour. A null-only hour stays empty (distinct from true 0).
	bounds := hourBounds(state, day)
	type acc struct {
		sum, weight                            float64
		intSum, intW, novSum, novW, prSum, prW float64
	}
	accs := [24]*acc{}
	for i := range accs {
		accs[i] = &acc{}
	}
	for _, e := range prof.Entries {
		if e.AI == nil || e.AI.Points == nil {
			continue
		}
		p := e.AI.Points
		for h := 0; h < 24; h++ {
			lo := maxF(e.Start, bounds[h])
			hi := minF(e.End, bounds[h+1])
			if hi <= lo {
				continue
			}
			w := hi - lo
			if p.Intensity != nil {
				accs[h].intSum += float64(*p.Intensity) * w
				accs[h].intW += w
			}
			if p.Novelty != nil {
				accs[h].novSum += float64(*p.Novelty) * w
				accs[h].novW += w
			}
			if p.Progress != nil {
				accs[h].prSum += float64(*p.Progress) * w
				accs[h].prW += w
			}
		}
	}
	for h := 0; h < 24; h++ {
		a := accs[h]
		if a.intW > 0 {
			prof.Hours[h].Intensity = a.intSum / a.intW
			prof.Hours[h].HasIntensity = true
		}
		if a.novW > 0 {
			prof.Hours[h].Novelty = a.novSum / a.novW
			prof.Hours[h].HasNovelty = true
		}
		if a.prW > 0 {
			prof.Hours[h].Progress = a.prSum / a.prW
			prof.Hours[h].HasProgress = true
		}
	}
	_ = now
	return prof, nil
}

// DayHourBounds returns the 25 civil hour boundaries of a day (state zone).
func DayHourBounds(state State, day string) [25]float64 {
	return hourBounds(state, day)
}

// hourBounds returns 25 civil hour boundaries for the day in state zone.
func hourBounds(state State, day string) [25]float64 {
	var bounds [25]float64
	loc, err := LoadZone(state.TimeZone)
	if err != nil {
		loc = time.UTC
	}
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return bounds
	}
	y, m, d := t.Date()
	for h := 0; h <= 24; h++ {
		bounds[h] = float64(time.Date(y, m, d, h, 0, 0, 0, loc).UnixMilli())
	}
	return bounds
}

// DayAxisSlices merges the day's entry slices into elementary axis
// segments (later entries paint over earlier ones) without gaps.
func DayAxisSlices(state State, day string) ([]WorthSlice, error) {
	start, end, err := DayBounds(state, day)
	if err != nil {
		return nil, err
	}
	all := []WorthSlice{}
	edgeSet := map[float64]bool{start: true, end: true}
	for _, e := range state.Entries {
		if e.End <= start || e.Start >= end {
			continue
		}
		for _, s := range EntrySlices(e, start, end) {
			all = append(all, s)
			edgeSet[s.From] = true
			edgeSet[s.To] = true
		}
	}
	edges := make([]float64, 0, len(edgeSet))
	for t := range edgeSet {
		edges = append(edges, t)
	}
	sort.Float64s(edges)
	out := []WorthSlice{}
	for i := 0; i < len(edges)-1; i++ {
		from, to := edges[i], edges[i+1]
		var active *WorthSlice
		for j := range all {
			if all[j].From <= from && to <= all[j].To {
				active = &all[j]
			}
		}
		if active == nil {
			continue
		}
		seg := *active
		seg.From, seg.To = from, to
		if n := len(out); n > 0 {
			last := &out[n-1]
			if last.EntryID == seg.EntryID && last.Worth == seg.Worth && last.Mixed == seg.Mixed &&
				last.Unallocated == seg.Unallocated && last.PartTitle == seg.PartTitle && last.To == seg.From {
				last.To = seg.To
				continue
			}
		}
		out = append(out, seg)
	}
	return out, nil
}

// DominantWorth returns the known worth with the most time on the day,
// or "" when nothing is classified.
func DominantWorth(prof DayProfile) string {
	best := ""
	bestMs := 0.0
	for _, w := range WorthValues {
		if prof.WorthMs[w] > bestMs {
			bestMs = prof.WorthMs[w]
			best = w
		}
	}
	return best
}
