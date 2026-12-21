package journal

import (
	"sort"
	"time"
)

// Entry selection for exports. Every function returns whole entries,
// oldest first, and never mutates its input. Migrated from the range-string
// dispatcher SelectEntries (js/analysis-export.js): callers now name the
// selection they want instead of passing a range string plus unused
// arguments. The on-disk range strings live in partialSelection, below.

// sortedEntries copies entries and sorts ascending by start, then end.
func sortedEntries(entries []Entry) []Entry {
	out := make([]Entry, len(entries))
	copy(out, entries)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Start != out[j].Start {
			return out[i].Start < out[j].Start
		}
		return out[i].End < out[j].End
	})
	return out
}

// AllEntries returns every entry, oldest first.
func AllEntries(entries []Entry) []Entry {
	return sortedEntries(entries)
}

// EntriesChangedSince returns entries that ended or were updated after
// lastExportAt (the analysis-copy marker), oldest first. A nil UpdatedAt
// counts as 0, exactly as the old "since" branch did.
func EntriesChangedSince(entries []Entry, lastExportAt float64) []Entry {
	out := []Entry{}
	for _, e := range sortedEntries(entries) {
		updated := 0.0
		if e.UpdatedAt != nil {
			updated = *e.UpdatedAt
		}
		if e.End > lastExportAt || updated > lastExportAt {
			out = append(out, e)
		}
	}
	return out
}

// DayEntriesWithPrevious returns the last entry that ended at or before
// dayStart (whole, even if it started days earlier) followed by every entry
// ending after dayStart, oldest first. The caller computes dayStart with
// MidnightMS so the zone choice stays visible at the call site.
func DayEntriesWithPrevious(entries []Entry, dayStart float64) []Entry {
	fromToday := []Entry{}
	var previous *Entry
	for _, e := range sortedEntries(entries) {
		if e.End > dayStart {
			fromToday = append(fromToday, e)
		} else {
			entry := e
			previous = &entry
		}
	}
	if previous != nil {
		return append([]Entry{*previous}, fromToday...)
	}
	return fromToday
}

// partialSelection picks the entries for a partial backup. rangeStr is the
// on-disk export range ("all", "since", "day"); anything else behaves like
// "day", and "since" without a marker means all entries — byte-identical to
// the old SelectEntries contract, kept here so the encoding side only sees
// plain entries.
func partialSelection(state State, rangeStr string, at float64) []Entry {
	var since *float64
	if state.LocalTransfer != nil && state.LocalTransfer.AnalysisCopiedAt != nil {
		v := *state.LocalTransfer.AnalysisCopiedAt
		since = &v
	}
	switch {
	case rangeStr == "all" || (rangeStr == "since" && since == nil):
		return AllEntries(state.Entries)
	case rangeStr == "since":
		return EntriesChangedSince(state.Entries, *since)
	default:
		loc, err := LoadZone(state.TimeZone)
		if err != nil {
			loc = time.UTC
		}
		return DayEntriesWithPrevious(state.Entries, MidnightMS(at, loc, 0))
	}
}
