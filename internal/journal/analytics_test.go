package journal

import (
	"math"
	"testing"
	"time"
)

func analyticsState(entries []Entry) State {
	deps := fixedDeps(1000)
	state := FreshState(deps)
	state.TimeZone = "Europe/Warsaw"
	state.Entries = entries
	return state
}

func dayStart(t *testing.T, state State, day string) float64 {
	t.Helper()
	start, _, err := DayBounds(state, day)
	mustNoErr(t, err)
	return start
}

func TestEntrySlicesMixedPartsAndRemainder(t *testing.T) {
	base := float64(1_000_000)
	e := testEntry("m", base, base+120*60000, "mieszany")
	e.AI = &EntryAI{
		Mixed: true,
		Parts: []AIPart{
			{Title: "Nauka", Minutes: aiFloatPtr(30), Worth: aiStrPtr("development")},
			{Title: "Przerwa", Minutes: aiFloatPtr(10), Worth: aiStrPtr("recovery")},
		},
	}
	slices := EntrySlices(e, base, base+120*60000)
	if len(slices) != 3 {
		t.Fatalf("expected 3 slices, got %+v", slices)
	}
	if slices[0].Worth != "development" || slices[0].To-slices[0].From != 30*60000 {
		t.Fatalf("part 1 wrong: %+v", slices[0])
	}
	if slices[1].Worth != "recovery" || slices[1].From != base+30*60000 {
		t.Fatalf("part 2 not sequential: %+v", slices[1])
	}
	if !slices[2].Unallocated || slices[2].To-slices[2].From != 80*60000 {
		t.Fatalf("remainder must stay unallocated: %+v", slices[2])
	}

	noSplit := testEntry("n", base, base+60000, "bez podzialu")
	noSplit.AI = &EntryAI{Mixed: true, Worth: aiStrPtr("development"),
		Parts: []AIPart{{Title: "a", Minutes: nil, Worth: aiStrPtr("routine")}}}
	got := EntrySlices(noSplit, base, base+60000)
	if len(got) != 1 || !got[0].Unallocated {
		t.Fatalf("no-minutes mixed must be one unallocated slice: %+v", got)
	}
}

func TestDayProfileTotalsPointsAndCoverage(t *testing.T) {
	empty := analyticsState(nil)
	base := dayStart(t, empty, "2026-01-15")
	min := 60000.0
	dev := testEntry("dev", base+8*3600000, base+8*3600000+60*min, "nauka")
	dev.AI = &EntryAI{Title: "Nauka", Worth: aiStrPtr("development"),
		Points: &AIPoints{Intensity: aiIntPtr(4)}}
	dist := testEntry("dist", base+9*3600000, base+9*3600000+30*min, "scroll")
	dist.AI = &EntryAI{Worth: aiStrPtr("distraction"),
		Points: &AIPoints{Intensity: aiIntPtr(0), Novelty: aiIntPtr(1)}}
	plain := testEntry("plain", base+10*3600000, base+10*3600000+30*min, "bez ai")
	plain.AI = &EntryAI{Points: &AIPoints{}} // null-only points
	state := analyticsState([]Entry{dev, dist, plain})

	prof, err := DayProfileOf(state, "2026-01-15", base+20*3600000)
	mustNoErr(t, err)
	if prof.RecordedMs != 120*min {
		t.Fatalf("recorded = %v, want %v", prof.RecordedMs, 120*min)
	}
	if prof.DevImportantMs != 60*min || prof.DistractionMs != 30*min {
		t.Fatalf("worth sums wrong: devImportant=%v distraction=%v", prof.DevImportantMs, prof.DistractionMs)
	}
	if prof.CoveragePct != 75 {
		t.Fatalf("coverage = %v, want 75", prof.CoveragePct)
	}
	if v, ok := prof.Hours[8].Value("intensity"); !ok || v != 4 {
		t.Fatalf("hour 8 intensity = %v,%v", v, ok)
	}
	if v, ok := prof.Hours[9].Value("intensity"); !ok || v != 0 {
		t.Fatalf("true zero must stay present: %v,%v", v, ok)
	}
	if _, ok := prof.Hours[10].Value("intensity"); ok {
		t.Fatalf("null-only hour must have no data")
	}
	if _, ok := prof.Hours[3].Value("novelty"); ok {
		t.Fatalf("empty hour must have no data")
	}
	if DominantWorth(prof) != "development" {
		t.Fatalf("dominant worth wrong")
	}
}

func TestDayBoundsUseCivilMidnightAcrossDST(t *testing.T) {
	state := analyticsState(nil)
	for _, tc := range []struct {
		day     string
		nextDay string
		hours   float64
	}{
		{day: "2026-03-29", nextDay: "2026-03-30", hours: 23},
		{day: "2026-10-25", nextDay: "2026-10-26", hours: 25},
	} {
		start, end, err := DayBounds(state, tc.day)
		mustNoErr(t, err)
		nextStart, _, err := DayBounds(state, tc.nextDay)
		mustNoErr(t, err)
		if end-start != tc.hours*3600000 {
			t.Errorf("%s length = %v ms, want %v hours", tc.day, end-start, tc.hours)
		}
		if end != nextStart {
			t.Errorf("%s end %v does not equal next civil midnight %v", tc.day, end, nextStart)
		}
		loc, err := time.LoadLocation(state.TimeZone)
		mustNoErr(t, err)
		at := time.UnixMilli(int64(start)).In(loc)
		if at.Hour() != 0 || at.Minute() != 0 {
			t.Errorf("%s starts at local %s, want midnight", tc.day, at)
		}
	}
}

func TestRecordedTotalsExposeOverlapAndExcludeRunningEntry(t *testing.T) {
	state := analyticsState(nil)
	base := dayStart(t, state, "2026-01-15")
	first := testEntry("first", base+8*3600000, base+10*3600000, "pierwszy")
	second := testEntry("second", base+9*3600000, base+11*3600000, "drugi")
	second.AI = &EntryAI{Worth: aiStrPtr("development")}
	state.Entries = []Entry{first, second}
	state.Current = &Running{Start: base + 11*3600000}

	recorded := RecordedMs(state, base, base+24*3600000)
	if recorded != 4*3600000 {
		t.Fatalf("recorded sums entry durations including overlap: got %v, want 4h", recorded)
	}
	totals := WorthTotals(state, base, base+24*3600000)
	if totals["unknown"] != 2*3600000 || totals["development"] != 2*3600000 {
		t.Fatalf("worth totals should expose known and unassessed entries: %+v", totals)
	}
	profile, err := DayProfileOf(state, "2026-01-15", base+12*3600000)
	mustNoErr(t, err)
	if profile.RecordedMs != recorded {
		t.Fatalf("day profile included the running entry: recorded %v want closed-entry total %v", profile.RecordedMs, recorded)
	}
	if math.Abs(profile.CoveragePct-50) > 0.0001 {
		t.Fatalf("coverage = %v, want 50%% of closed-entry time", profile.CoveragePct)
	}
	if len(profile.Entries) != 2 {
		t.Fatalf("day profile entries = %d, want only two closed entries", len(profile.Entries))
	}
}

func TestActivityStatsFamilyRollupAndUnallocated(t *testing.T) {
	deps := fixedDeps(1000)
	s1 := stampFreshCluster(Cluster{ID: "p", Name: "Rozwój"}, deps)
	s2 := stampFreshCluster(Cluster{ID: "c", Name: "Pisanie", ParentID: strPtrCopy("p")}, deps)
	h := 3600000.0
	e1 := testEntry("e1", 0, 30*60000, "pisanie rano")
	e2 := testEntry("e2", 2*h, 2*h+90*60000, "pisanie wieczorem")
	mixed := testEntry("mx", 5*h, 5*h+45*60000, "wszystko naraz")
	mixed.AI = &EntryAI{Mixed: true, Parts: []AIPart{{Title: "a", Minutes: nil}}}

	assign := func(id, cluster string, e Entry) Assignment {
		return Assignment{ID: id, Origin: "manual", Kind: "single", ClusterIDs: []string{cluster}, EntryRevision: e.RevisionID}
	}
	state := analyticsState([]Entry{e1, e2, mixed})
	state.Collections.Clusters = []Cluster{s1, s2}
	state.Collections.Classifications = []Assignment{assign("e1", "c", e1), assign("e2", "c", e2)}

	res := ActivityStats(state)
	if res.UnallocatedEntries != 1 {
		t.Fatalf("unallocated entries = %d, want 1", res.UnallocatedEntries)
	}
	var parentRow, childRow *ActivityRow
	for i := range res.Rows {
		if res.Rows[i].Cluster.ID == "p" {
			parentRow = &res.Rows[i]
		}
		if res.Rows[i].Cluster.ID == "c" {
			childRow = &res.Rows[i]
		}
	}
	if parentRow == nil || childRow == nil {
		t.Fatalf("missing rows: %+v", res.Rows)
	}
	if parentRow.AllocatedMs != 120*60000 || parentRow.Occurrences != 2 || parentRow.Singles != 2 {
		t.Fatalf("parent rollup wrong: %+v", parentRow)
	}
	if parentRow.MeanMs != 60*60000 || parentRow.MedianMs != 60*60000 {
		t.Fatalf("parent median/mean wrong: median=%v mean=%v", parentRow.MedianMs, parentRow.MeanMs)
	}
	if parentRow.LastMs != 2*3600000+90*60000 {
		t.Fatalf("parent last = %v", parentRow.LastMs)
	}
	if childRow.AllocatedMs != parentRow.AllocatedMs {
		t.Fatalf("child allocated should equal parent here: %+v vs %+v", childRow, parentRow)
	}
	history := ActivityEntries(state, "p")
	if len(history) != 2 || history[0].ID != "e2" {
		t.Fatalf("family history wrong: %v", entryIDs(history))
	}
}

func TestAchievementsAndTransitions(t *testing.T) {
	empty := analyticsState(nil)
	base := dayStart(t, empty, "2026-01-15")
	min := 60000.0
	mk := func(id string, start float64, worth, achText string) Entry {
		e := testEntry(id, start, start+30*min, id+" notatka")
		e.AI = &EntryAI{Worth: aiStrPtr(worth)}
		if achText != "" {
			e.AI.Achievement = &AIAchievement{Text: achText, Kind: "milestone", Stars: 3}
		}
		return e
	}
	a := mk("a", base+8*3600000, "development", "Pierwszy szkic")
	b := mk("b", base+9*3600000, "development", "")
	c := mk("c", base+10*3600000, "important", "")
	d := mk("d", base+11*3600000, "development", "")
	state := analyticsState([]Entry{a, b, c, d})
	parent := stampFreshCluster(Cluster{ID: "p", Name: "Rozwój"}, fixedDeps(1000))
	child := stampFreshCluster(Cluster{ID: "ch", Name: "Pisanie", ParentID: strPtrCopy("p")}, fixedDeps(1000))
	state.Collections.Clusters = []Cluster{parent, child}
	state.Collections.Classifications = []Assignment{
		{ID: "a", Origin: "manual", Kind: "single", ClusterIDs: []string{"ch"}, EntryRevision: a.RevisionID},
	}

	items := AchievementsInRange(state, base, base+86400000)
	if len(items) != 1 || items[0].Text != "Pierwszy szkic" || items[0].Stars != 3 {
		t.Fatalf("achievement index wrong: %+v", items)
	}
	if items[0].Area != "Rozwój" {
		t.Fatalf("area should be root name, got %q", items[0].Area)
	}
	if items[0].Day != "2026-01-15" {
		t.Fatalf("achievement day = %q", items[0].Day)
	}
	counts := AchievementCounts(items)
	if counts["milestone"] != 1 {
		t.Fatalf("kind counts wrong: %v", counts)
	}

	tr := WorthTransitions(state, base, base+86400000)
	found := false
	for _, s := range tr {
		if s.From == "development" && s.To == "important" && s.Count == 1 && s.Denominator == 2 {
			found = true
		}
	}
	if !found {
		t.Fatalf("transition dev->important with denominator 2 missing: %+v", tr)
	}
	occ := TransitionOccurrences(state, base, base+86400000, "development", "important")
	if len(occ) != 1 || occ[0] != base+9*3600000 {
		t.Fatalf("transition occurrences wrong: %v", occ)
	}

	// Tag overlay overlaps worth totals.
	a.AI.Tags = []string{"sport", "social"}
	sportMs, socialMs := TagHoursMs(state, base, base+86400000)
	if sportMs != 30*min || socialMs != 30*min {
		t.Fatalf("tag overlays wrong: sport=%v social=%v", sportMs, socialMs)
	}
}
