package journal

import (
	"sort"
	"time"
)

// SelectEntries transliterates selectEntries() from js/analysis-export.js:
// whole entries in the requested range, oldest first. Ranges: "all",
// "since" (requires the since marker; none means all), and anything else
// behaves like "day" (today plus the last earlier entry whole). A nil loc
// means UTC.
func SelectEntries(state State, rangeStr string, now float64, since *float64, loc *time.Location) []Entry {
	entries := make([]Entry, len(state.Entries))
	copy(entries, state.Entries)
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Start != entries[j].Start {
			return entries[i].Start < entries[j].Start
		}
		return entries[i].End < entries[j].End
	})
	if rangeStr == "all" || (rangeStr == "since" && since == nil) {
		return entries
	}
	if rangeStr == "since" {
		out := []Entry{}
		for _, e := range entries {
			updated := 0.0
			if e.UpdatedAt != nil {
				updated = *e.UpdatedAt
			}
			if e.End > *since || updated > *since {
				out = append(out, e)
			}
		}
		return out
	}
	today := MidnightMS(now, locOrUTC(loc), 0)
	fromToday := []Entry{}
	earlier := []Entry{}
	for _, e := range entries {
		if e.End > today {
			fromToday = append(fromToday, e)
		} else {
			earlier = append(earlier, e)
		}
	}
	if len(earlier) > 0 {
		return append([]Entry{earlier[len(earlier)-1]}, fromToday...)
	}
	return fromToday
}
