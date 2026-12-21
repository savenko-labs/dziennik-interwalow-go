package journal

import "testing"

func selectionEntry(id, s, e, note string) Entry {
	entry := testEntry(id, parseMS(s), parseMS(e), note)
	entry.RevisionID = "r-" + id
	upd := entry.End
	entry.UpdatedAt = &upd
	return entry
}

func selectionState() State {
	st := FreshState(fixedDeps(9800))
	st.Entries = []Entry{
		selectionEntry("gra", "2026-12-04T19:00:00+01:00", "2026-12-04T22:30:00+01:00", "Total War"),
		selectionEntry("rutyna", "2026-12-04T22:30:00+01:00", "2026-12-04T23:10:00+01:00", "Rutyna przed snem"),
		selectionEntry("sen", "2026-12-04T23:10:00+01:00", "2026-12-05T07:40:00+01:00", "Sen"),
		selectionEntry("rano", "2026-12-05T07:40:00+01:00", "2026-12-05T08:30:00+01:00", "Poranna rutyna"),
	}
	st.Entries[3].Blocked = true
	st.Session = &Session{Start: parseMS("2026-12-04T19:00:00+01:00")}
	st.Current = &Running{Start: parseMS("2026-12-05T08:30:00+01:00")}
	return st
}

func TestDayEntriesWithPreviousWholePrevious(t *testing.T) {
	loc := warsawLoc(t)
	st := selectionState()
	dayStart := MidnightMS(parseMS("2026-12-05T09:00:00+01:00"), loc, 0)
	got := DayEntriesWithPrevious(st.Entries, dayStart)
	if ids := entryIDs(got); !idsEqual(ids, []string{"rutyna", "sen", "rano"}) {
		t.Errorf("day ids = %v", ids)
	}
}

func TestDayEntriesWithPreviousLateNight(t *testing.T) {
	loc := warsawLoc(t)
	entries := []Entry{
		selectionEntry("wieczor", "2026-12-04T20:00:00+01:00", "2026-12-04T22:00:00+01:00", "Kolacja"),
		selectionEntry("gra", "2026-12-04T22:00:00+01:00", "2026-12-05T02:30:00+01:00", "Granie do drugiej"),
		selectionEntry("sen", "2026-12-05T02:30:00+01:00", "2026-12-05T10:00:00+01:00", "Sen"),
	}
	dayStart := MidnightMS(parseMS("2026-12-05T11:00:00+01:00"), loc, 0)
	got := DayEntriesWithPrevious(entries, dayStart)
	if ids := entryIDs(got); !idsEqual(ids, []string{"wieczor", "gra", "sen"}) {
		t.Errorf("ids = %v", ids)
	}
}

func TestEntriesChangedSince(t *testing.T) {
	st := selectionState()
	since := parseMS("2026-12-05T07:00:00+01:00")
	for i := range st.Entries {
		if st.Entries[i].ID == "gra" {
			upd := parseMS("2026-12-05T08:00:00+01:00")
			st.Entries[i].UpdatedAt = &upd
		}
	}
	got := EntriesChangedSince(st.Entries, since)
	if ids := entryIDs(got); !idsEqual(ids, []string{"gra", "sen", "rano"}) {
		t.Errorf("since ids = %v", ids)
	}
	// "since" without a marker selects everything (partialSelection rule).
	all := partialSelection(st, "since", since)
	if ids := entryIDs(all); !idsEqual(ids, []string{"gra", "rutyna", "sen", "rano"}) {
		t.Errorf("since without marker = %v", ids)
	}
	// Ascending order by start, input order untouched.
	if ids := entryIDs(AllEntries(st.Entries)); !idsEqual(ids, []string{"gra", "rutyna", "sen", "rano"}) {
		t.Errorf("all order = %v", ids)
	}
	if ids := entryIDs(st.Entries); !idsEqual(ids, []string{"gra", "rutyna", "sen", "rano"}) {
		t.Errorf("state order mutated: %v", ids)
	}
}

func TestDayEntriesWithPreviousCurrentOnlyExcluded(t *testing.T) {
	loc := warsawLoc(t)
	got := DayEntriesWithPrevious(nil, MidnightMS(parseMS("2026-12-05T09:00:00+01:00"), loc, 0))
	if len(got) != 0 {
		t.Errorf("current-only selection = %v", got)
	}
}
