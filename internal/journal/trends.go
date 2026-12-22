package journal

import "sort"

// Trends helpers: worth proportions are plain WorthTotals; this file adds
// tag overlays, daily points, observed transitions and achievements.

// TagHoursMs returns milliseconds tagged sport / social in [from, to].
// Tags are entry-level and overlap worth buckets on purpose.
func TagHoursMs(state State, from, to float64) (sportMs, socialMs float64) {
	for _, e := range state.Entries {
		if e.End <= from || e.Start >= to || e.AI == nil {
			continue
		}
		wantSport, wantSocial := false, false
		for _, t := range e.AI.Tags {
			if t == "sport" {
				wantSport = true
			}
			if t == "social" {
				wantSocial = true
			}
		}
		if !wantSport && !wantSocial {
			continue
		}
		dur := 0.0
		for _, s := range EntrySlices(e, from, to) {
			dur += s.To - s.From
		}
		if wantSport {
			sportMs += dur
		}
		if wantSocial {
			socialMs += dur
		}
	}
	return sportMs, socialMs
}

type DailyPoint struct {
	Day   string
	Value float64
	Has   bool
}

// DailyPoints returns duration-weighted daily averages for one points
// metric ("intensity" | "novelty" | "progress") over consecutive days.
func DailyPoints(state State, fromDay string, days int, metric string) []DailyPoint {
	out := make([]DailyPoint, days)
	for i := 0; i < days; i++ {
		day, err := AddDays(fromDay, i)
		if err != nil {
			return out
		}
		out[i].Day = day
		start, end, err := DayBounds(state, day)
		if err != nil {
			continue
		}
		sum, weight := 0.0, 0.0
		for _, e := range state.Entries {
			if e.AI == nil || e.AI.Points == nil || e.End <= start || e.Start >= end {
				continue
			}
			var v *int
			switch metric {
			case "intensity":
				v = e.AI.Points.Intensity
			case "novelty":
				v = e.AI.Points.Novelty
			case "progress":
				v = e.AI.Points.Progress
			}
			if v == nil {
				continue
			}
			lo := maxF(e.Start, start)
			hi := minF(e.End, end)
			if hi > lo {
				sum += float64(*v) * (hi - lo)
				weight += hi - lo
			}
		}
		if weight > 0 {
			out[i].Value = sum / weight
			out[i].Has = true
		}
	}
	return out
}

// WeeklyPoints averages DailyPoints into 7-day blocks starting at fromDay.
func WeeklyPoints(daily []DailyPoint) []DailyPoint {
	out := []DailyPoint{}
	for i := 0; i < len(daily); i += 7 {
		end := i + 7
		if end > len(daily) {
			end = len(daily)
		}
		sum, n := 0.0, 0
		for _, d := range daily[i:end] {
			if d.Has {
				sum += d.Value * 1
				n++
			}
		}
		p := DailyPoint{Day: daily[i].Day}
		if n > 0 {
			p.Value = sum / float64(n)
			p.Has = true
		}
		out = append(out, p)
	}
	return out
}

type TransitionStat struct {
	From        string
	To          string
	Count       int
	Denominator int // occurrences of From followed by any classified entry
}

// WorthTransitions counts observed transitions between consecutive
// classified (single, known-worth) entries in [from, to]. Descriptive
// only; never causal.
func WorthTransitions(state State, from, to float64) []TransitionStat {
	seq := []struct {
		worth string
		at    float64
	}{}
	for _, e := range state.Entries {
		if e.End <= from || e.Start >= to {
			continue
		}
		if e.AI == nil || e.AI.Mixed || len(e.AI.Parts) > 0 {
			continue
		}
		w := AIWorth(e)
		if w == "" {
			continue
		}
		seq = append(seq, struct {
			worth string
			at    float64
		}{w, e.Start})
	}
	sort.SliceStable(seq, func(i, j int) bool { return seq[i].at < seq[j].at })
	type key struct{ from, to string }
	counts := map[key]int{}
	denoms := map[string]int{}
	for i := 0; i+1 < len(seq); i++ {
		denoms[seq[i].worth]++
		counts[key{seq[i].worth, seq[i+1].worth}]++
	}
	out := []TransitionStat{}
	for k, c := range counts {
		out = append(out, TransitionStat{From: k.from, To: k.to, Count: c, Denominator: denoms[k.from]})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Denominator != out[j].Denominator {
			return out[i].Denominator > out[j].Denominator
		}
		return out[i].From+out[i].To < out[j].From+out[j].To
	})
	return out
}

// TransitionOccurrences lists start instants of entries that began a
// from->to transition, for the expandable pattern detail.
func TransitionOccurrences(state State, fromMs, toMs float64, fromWorth, toWorth string) []float64 {
	seq := []struct {
		worth string
		at    float64
		id    string
	}{}
	for _, e := range state.Entries {
		if e.End <= fromMs || e.Start >= toMs {
			continue
		}
		if e.AI == nil || e.AI.Mixed || len(e.AI.Parts) > 0 {
			continue
		}
		w := AIWorth(e)
		if w == "" {
			continue
		}
		seq = append(seq, struct {
			worth string
			at    float64
			id    string
		}{w, e.Start, e.ID})
	}
	sort.SliceStable(seq, func(i, j int) bool { return seq[i].at < seq[j].at })
	out := []float64{}
	for i := 0; i+1 < len(seq); i++ {
		if seq[i].worth == fromWorth && seq[i+1].worth == toWorth {
			out = append(out, seq[i].at)
		}
	}
	return out
}

type AchievementItem struct {
	EntryID    string
	Day        string
	At         float64
	Text       string
	Kind       string
	Stars      int
	Title      string
	Note       string
	DurationMs float64
	Area       string
	Worth      string
}

// AchievementsInRange indexes every entry achievement intersecting
// [from, to], newest first.
func AchievementsInRange(state State, from, to float64) []AchievementItem {
	rows := assignmentByEntry(state)
	out := []AchievementItem{}
	for _, e := range state.Entries {
		if e.AI == nil || e.AI.Achievement == nil {
			continue
		}
		if e.End <= from || e.Start >= to {
			continue
		}
		ach := e.AI.Achievement
		title := AITitle(e)
		if title == "" {
			title = e.Note
		}
		area := ""
		if a := currentAssignmentFor(state, rows, e); a != nil {
			if mids := mentionClusters(a); len(mids) > 0 {
				area = AreaNameForCluster(state, mids[0])
			}
		}
		out = append(out, AchievementItem{
			EntryID:    e.ID,
			Day:        DayKey(e.Start, state.TimeZone),
			At:         e.Start,
			Text:       ach.Text,
			Kind:       ach.Kind,
			Stars:      ach.Stars,
			Title:      title,
			Note:       e.Note,
			DurationMs: e.End - e.Start,
			Area:       area,
			Worth:      AIWorth(e),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].At != out[j].At {
			return out[i].At > out[j].At
		}
		return out[i].EntryID < out[j].EntryID
	})
	return out
}

// AchievementCounts counts items by kind (failed_attempt included; the
// UI separates it visually).
func AchievementCounts(items []AchievementItem) map[string]int {
	counts := map[string]int{}
	for _, it := range items {
		counts[it.Kind]++
	}
	return counts
}
