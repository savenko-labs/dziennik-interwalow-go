package main

import (
	"testing"

	"dziennik-interwalow-go/internal/journal"
)

func TestExactActivityGroupsUseDisplayedLabelsAndClipPeriod(t *testing.T) {
	st := journal.State{Entries: []journal.Entry{
		{ID: "older", Start: 1, End: 4, Note: "Ten sam tekst"},
		{ID: "newer", Start: 5, End: 8, Note: "notatka zastąpiona tytułem", AI: &journal.EntryAI{Title: "Ten sam tekst"}},
		{ID: "blank-title", Start: 4, End: 5, Note: "Ten sam tekst", AI: &journal.EntryAI{Title: "   "}},
		{ID: "different", Start: 2, End: 3, Note: "ten sam tekst"},
		{ID: "blank", Start: 2, End: 3, Note: "   "},
		{ID: "empty", Start: 2, End: 3},
	}}

	groups := exactActivityGroups(st, 0, 6)
	if len(groups) != 2 {
		t.Fatalf("groups = %#v, want only two nonblank exact labels", groups)
	}
	if groups[0].label != "Ten sam tekst" || groups[0].totalMs != 5 {
		t.Fatalf("first group = %#v, want matching note/title text clipped to 5 ms", groups[0])
	}
	if len(groups[0].entries) != 3 || groups[0].entries[0].ID != "newer" {
		t.Fatalf("group source entries = %#v, want latest first", groups[0].entries)
	}
	if groups[1].label != "ten sam tekst" {
		t.Fatalf("different displayed label was merged: %#v", groups[1])
	}
}
