package journal

import "testing"

func analysisEntry(id, s, e, note string) Entry {
	entry := testEntry(id, parseMS(s), parseMS(e), note)
	entry.RevisionID = "r-" + id
	upd := entry.End
	entry.UpdatedAt = &upd
	return entry
}

func analysisState() State {
	st := FreshState(fixedDeps(9800))
	st.Entries = []Entry{
		analysisEntry("gra", "2026-12-04T19:00:00+01:00", "2026-12-04T22:30:00+01:00", "Total War"),
		analysisEntry("rutyna", "2026-12-04T22:30:00+01:00", "2026-12-04T23:10:00+01:00", "Rutyna przed snem"),
		analysisEntry("sen", "2026-12-04T23:10:00+01:00", "2026-12-05T07:40:00+01:00", "Sen"),
		analysisEntry("rano", "2026-12-05T07:40:00+01:00", "2026-12-05T08:30:00+01:00", "Poranna rutyna"),
	}
	st.Entries[3].Blocked = true
	st.Session = &Session{Start: parseMS("2026-12-04T19:00:00+01:00")}
	st.Current = &Running{Start: parseMS("2026-12-05T08:30:00+01:00")}
	return st
}

func TestSelectEntriesDayWholePrevious(t *testing.T) {
	loc := warsawLoc(t)
	st := analysisState()
	now := parseMS("2026-12-05T09:00:00+01:00")
	got := SelectEntries(st, "day", now, nil, loc)
	if ids := entryIDs(got); !idsEqual(ids, []string{"rutyna", "sen", "rano"}) {
		t.Errorf("day ids = %v", ids)
	}
}

func TestSelectEntriesDayLateNight(t *testing.T) {
	loc := warsawLoc(t)
	st := analysisState()
	st.Entries = []Entry{
		analysisEntry("wieczor", "2026-12-04T20:00:00+01:00", "2026-12-04T22:00:00+01:00", "Kolacja"),
		analysisEntry("gra", "2026-12-04T22:00:00+01:00", "2026-12-05T02:30:00+01:00", "Granie do drugiej"),
		analysisEntry("sen", "2026-12-05T02:30:00+01:00", "2026-12-05T10:00:00+01:00", "Sen"),
	}
	got := SelectEntries(st, "day", parseMS("2026-12-05T11:00:00+01:00"), nil, loc)
	if ids := entryIDs(got); !idsEqual(ids, []string{"wieczor", "gra", "sen"}) {
		t.Errorf("ids = %v", ids)
	}
}

func TestSelectEntriesSince(t *testing.T) {
	loc := warsawLoc(t)
	st := analysisState()
	now := parseMS("2026-12-05T09:00:00+01:00")
	since := parseMS("2026-12-05T07:00:00+01:00")
	for i := range st.Entries {
		if st.Entries[i].ID == "gra" {
			upd := parseMS("2026-12-05T08:00:00+01:00")
			st.Entries[i].UpdatedAt = &upd
		}
	}
	got := SelectEntries(st, "since", now, &since, loc)
	if ids := entryIDs(got); !idsEqual(ids, []string{"gra", "sen", "rano"}) {
		t.Errorf("since ids = %v", ids)
	}
	all := SelectEntries(st, "all", now, nil, loc)
	sinceNone := SelectEntries(st, "since", now, nil, loc)
	if !idsEqual(entryIDs(sinceNone), entryIDs(all)) {
		t.Errorf("since without marker = %v, all = %v", entryIDs(sinceNone), entryIDs(all))
	}
	// Ascending order by start.
	if ids := entryIDs(all); !idsEqual(ids, []string{"gra", "rutyna", "sen", "rano"}) {
		t.Errorf("all order = %v", ids)
	}
	// Input order untouched.
	if ids := entryIDs(st.Entries); !idsEqual(ids, []string{"gra", "rutyna", "sen", "rano"}) {
		t.Errorf("state order mutated: %v", ids)
	}
}

func TestSelectEntriesCurrentOnlyExcluded(t *testing.T) {
	loc := warsawLoc(t)
	st := FreshState(fixedDeps(9900))
	st.Session = &Session{Start: parseMS("2026-12-05T08:00:00+01:00")}
	st.Current = &Running{Start: parseMS("2026-12-05T08:00:00+01:00")}
	got := SelectEntries(st, "day", parseMS("2026-12-05T09:00:00+01:00"), nil, loc)
	if len(got) != 0 {
		t.Errorf("current-only selection = %v", got)
	}
}
