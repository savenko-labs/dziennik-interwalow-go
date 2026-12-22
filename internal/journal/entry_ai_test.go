package journal

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func aiStrPtr(s string) *string { return &s }
func aiIntPtr(i int) *int       { return &i }
func aiFloatPtr(f float64) *float64 {
	return &f
}

func aiSample() *EntryAI {
	return &EntryAI{
		Title: "Poranne pisanie",
		Worth: aiStrPtr("development"),
		Tags:  []string{"sport"},
		Points: &AIPoints{
			Intensity: aiIntPtr(2), Novelty: aiIntPtr(3), Progress: aiIntPtr(1),
		},
		Achievement: &AIAchievement{Text: "Pierwszy szkic", Kind: "milestone", Stars: 3},
	}
}

func aiLocalState(ai *EntryAI) State {
	deps := fixedDeps(1000)
	local := FreshState(deps)
	e := testEntry("a", 10, 20, "lokalna notatka")
	e.AI = ai
	// Protected in window mode (past the export instant below).
	e.UpdatedAt = float64Ptr(150)
	local.Entries = []Entry{e}
	return local
}

func aiPacket(t *testing.T, mutate func(*Entry)) BackupPacket {
	t.Helper()
	deps := fixedDeps(1000)
	source := FreshState(deps)
	e := testEntry("a", 10, 20, "lokalna notatka")
	if mutate != nil {
		mutate(&e)
	}
	source.Entries = []Entry{e}
	packet, err := DecodeBackup(EncodeBackup(source, 100, []any{}))
	mustNoErr(t, err)
	return packet
}

func TestAIExportTemplateAndGuide(t *testing.T) {
	deps := fixedDeps(1000)
	state := FreshState(deps)
	state.Entries = []Entry{testEntry("a", 10, 20, "notatka")}

	text := EncodeBackup(state, 100, []any{})
	if !strings.Contains(text, `"aiGuide"`) || !strings.Contains(text, "development") {
		t.Fatalf("export missing aiGuide: %s", text[:min(400, len(text))])
	}
	packet, err := DecodeBackup(text)
	mustNoErr(t, err)
	if len(packet.Incoming.Entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(packet.Incoming.Entries))
	}
	ai := packet.Incoming.Entries[0].AI
	if ai == nil || !IsEmptyEntryAI(ai) {
		t.Fatalf("template ai not decoded as empty block: %+v", ai)
	}

	partial, ok := EncodePartialBackup(state, "", 100, []any{}, deps)
	if !ok || !strings.Contains(partial, `"aiGuide"`) {
		t.Fatalf("partial export missing aiGuide")
	}
}

func TestAIRoundTripPreservesUnknownSubfields(t *testing.T) {
	deps := fixedDeps(1000)
	state := FreshState(deps)
	ai := aiSample()
	ai.Extra = map[string]json.RawMessage{"futureHow": json.RawMessage(`{"x":1}`)}
	ai.Points.Extra = map[string]json.RawMessage{"futureP": json.RawMessage(`2`)}
	ai.Achievement.Extra = map[string]json.RawMessage{"futureA": json.RawMessage(`"y"`)}
	ai.Mixed = true
	ai.Parts = []AIPart{{Title: "Część", Minutes: aiFloatPtr(5), Worth: aiStrPtr("recovery"),
		Extra: map[string]json.RawMessage{"futurePart": json.RawMessage(`true`)}}, {Title: "Reszta", Minutes: nil, Worth: nil}}
	e := testEntry("a", 10, 20, "notatka")
	e.AI = ai
	state.Entries = []Entry{e}

	packet, err := DecodeBackup(EncodeBackup(state, 100, []any{}))
	mustNoErr(t, err)
	got := packet.Incoming.Entries[0].AI
	if got == nil || got.Title != "Poranne pisanie" || got.Worth == nil || *got.Worth != "development" {
		t.Fatalf("ai title/worth lost: %+v", got)
	}
	if _, ok := got.Extra["futureHow"]; !ok {
		t.Fatalf("unknown ai subfield lost: %v", got.Extra)
	}
	if _, ok := got.Points.Extra["futureP"]; !ok {
		t.Fatalf("unknown points subfield lost")
	}
	if _, ok := got.Achievement.Extra["futureA"]; !ok {
		t.Fatalf("unknown achievement subfield lost")
	}
	if len(got.Parts) != 2 || got.Parts[0].Minutes == nil || *got.Parts[0].Minutes != 5 || got.Parts[1].Minutes != nil {
		t.Fatalf("parts lost: %+v", got.Parts)
	}
	if _, ok := got.Parts[0].Extra["futurePart"]; !ok {
		t.Fatalf("unknown part subfield lost")
	}
	// Re-export keeps the unknown fields too.
	text := EncodeBackup(packet.Incoming, 200, []any{})
	for _, needle := range []string{"futureHow", "futureP", "futureA", "futurePart"} {
		if !strings.Contains(text, needle) {
			t.Fatalf("re-export lost %s", needle)
		}
	}
}

func TestAIOnlyImportNoConflictKeepsLocalCore(t *testing.T) {
	local := aiLocalState(nil)
	localRev := local.Entries[0].RevisionID
	packet := aiPacket(t, func(e *Entry) { e.AI = aiSample() })

	plan, err := PlanImportMode(local, packet, ImportMergeDesktop)
	mustNoErr(t, err)
	if len(plan.Conflicts) != 0 {
		t.Fatalf("ai-only diff became a conflict: %+v", plan.Conflicts)
	}
	if len(plan.AIUpdates) != 1 || plan.AIIgnoredCoreDiff != 0 || plan.AIInvalid != 0 {
		t.Fatalf("unexpected ai plan: updates=%d ignored=%d invalid=%d", len(plan.AIUpdates), plan.AIIgnoredCoreDiff, plan.AIInvalid)
	}

	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMergeDesktop, 200, fixedDeps(200))
	mustNoErr(t, err)
	got := next.Entries[0]
	if got.Note != "lokalna notatka" || got.RevisionID != localRev || got.Start != 10 || got.End != 20 {
		t.Fatalf("local core changed: %+v", got)
	}
	if got.AI == nil || got.AI.Title != "Poranne pisanie" {
		t.Fatalf("ai not applied: %+v", got.AI)
	}
}

func TestAIImportWithCoreDiffKeepsLocalAndCountsIgnored(t *testing.T) {
	local := aiLocalState(nil)
	localRev := local.Entries[0].RevisionID
	packet := aiPacket(t, func(e *Entry) {
		e.Note = "cudza notatka"
		e.End = 99
		e.AI = aiSample()
	})

	plan, err := PlanImportMode(local, packet, ImportMergeDesktop)
	mustNoErr(t, err)
	if len(plan.AIUpdates) != 1 || plan.AIIgnoredCoreDiff != 1 {
		t.Fatalf("expected 1 update with ignored core diff, got %+v", plan)
	}
	if len(plan.Conflicts) != 1 {
		t.Fatalf("expected the core conflict to remain, got %d", len(plan.Conflicts))
	}

	choices := ImportChoices{Entries: map[string]EntryChoice{"a": EntryKeepLocal}}
	next, err := ResolveImport(local, packet, choices, ImportMergeDesktop, 200, fixedDeps(200))
	mustNoErr(t, err)
	got := next.Entries[0]
	if got.Note != "lokalna notatka" || got.End != 20 || got.RevisionID != localRev {
		t.Fatalf("local core not kept: %+v", got)
	}
	if got.AI == nil || got.AI.Title != "Poranne pisanie" {
		t.Fatalf("ai not applied over kept core: %+v", got.AI)
	}
}

func TestAIInvalidBlockSkippedNotApplied(t *testing.T) {
	local := aiLocalState(nil)
	packet := aiPacket(t, func(e *Entry) {
		e.AI = &EntryAI{Title: "Zła", Worth: aiStrPtr("bogus"),
			Points: &AIPoints{Intensity: aiIntPtr(9)}}
	})

	plan, err := PlanImportMode(local, packet, ImportMergeDesktop)
	mustNoErr(t, err)
	if plan.AIInvalid != 1 || len(plan.AIUpdates) != 0 {
		t.Fatalf("expected invalid ai skipped, got invalid=%d updates=%d", plan.AIInvalid, len(plan.AIUpdates))
	}
	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMergeDesktop, 200, fixedDeps(200))
	mustNoErr(t, err)
	if next.Entries[0].AI != nil {
		t.Fatalf("invalid ai stored: %+v", next.Entries[0].AI)
	}
	if next.Entries[0].Note != "lokalna notatka" {
		t.Fatalf("note corrupted: %q", next.Entries[0].Note)
	}
}

func TestAITemplateDoesNotEraseLocalBlock(t *testing.T) {
	local := aiLocalState(aiSample())
	// Incoming carries only the empty template (plain export, no ai filled).
	packet := aiPacket(t, nil)

	plan, err := PlanImportMode(local, packet, ImportMergeDesktop)
	mustNoErr(t, err)
	if len(plan.AIUpdates) != 0 {
		t.Fatalf("empty template counted as update")
	}
	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMergeDesktop, 200, fixedDeps(200))
	mustNoErr(t, err)
	got := next.Entries[0].AI
	if got == nil || got.Title != "Poranne pisanie" {
		t.Fatalf("local ai erased by template: %+v", got)
	}
}

func TestAIWindowModeAppliesToProtectedAndBase(t *testing.T) {
	// Protected entry (local UpdatedAt=150 > export 100): ai-only diff
	// must not be a conflict even in window mode.
	local := aiLocalState(nil)
	packet := aiPacket(t, func(e *Entry) { e.AI = aiSample() })
	plan, err := PlanImportMode(local, packet, ImportMerge)
	mustNoErr(t, err)
	if len(plan.Conflicts) != 0 || len(plan.AIUpdates) != 1 {
		t.Fatalf("window protected: conflicts=%d updates=%d", len(plan.Conflicts), len(plan.AIUpdates))
	}
	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 200, fixedDeps(200))
	mustNoErr(t, err)
	if next.Entries[0].AI == nil || next.Entries[0].AI.Title != "Poranne pisanie" {
		t.Fatalf("ai not applied in window mode")
	}
	if next.Entries[0].Note != "lokalna notatka" {
		t.Fatalf("note changed in window mode: %q", next.Entries[0].Note)
	}
}

func TestAIWindowBaseKeepsLocalCore(t *testing.T) {
	// Base entry (UpdatedAt <= export instant): the incoming snapshot
	// carries a changed note/end plus a valid ai block. Window mode
	// would replace the entry wholesale; only ai may be applied.
	deps := fixedDeps(1000)
	local := FreshState(deps)
	base := testEntry("a", 10, 20, "lokalna notatka") // UpdatedAt = End = 20 <= 100
	local.Entries = []Entry{base}

	source := FreshState(deps)
	incoming := testEntry("a", 10, 99, "cudza notatka")
	incoming.AI = aiSample()
	source.Entries = []Entry{incoming}
	packet, err := DecodeBackup(EncodeBackup(source, 100, []any{}))
	mustNoErr(t, err)

	plan, err := PlanImportMode(local, packet, ImportMerge)
	mustNoErr(t, err)
	if len(plan.AIUpdates) != 1 || plan.AIIgnoredCoreDiff != 1 || len(plan.Conflicts) != 0 {
		t.Fatalf("plan: updates=%d ignored=%d conflicts=%d", len(plan.AIUpdates), plan.AIIgnoredCoreDiff, len(plan.Conflicts))
	}
	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 200, fixedDeps(200))
	mustNoErr(t, err)
	got := next.Entries[0]
	if got.Note != "lokalna notatka" || got.End != 20 || got.Start != 10 || got.RevisionID != base.RevisionID {
		t.Fatalf("window base core overwritten: %+v", got)
	}
	if got.AI == nil || got.AI.Title != "Poranne pisanie" {
		t.Fatalf("ai not applied on window base: %+v", got.AI)
	}
}

func TestOldBackupWithoutAIImportsUnchanged(t *testing.T) {
	raw, err := os.ReadFile("../../backup-testowy.json")
	mustNoErr(t, err)
	packet, err := DecodeBackup(string(raw))
	mustNoErr(t, err)
	if len(packet.Incoming.Entries) == 0 {
		t.Fatalf("fixture has no entries")
	}
	for i, e := range packet.Incoming.Entries {
		if e.AI != nil {
			t.Fatalf("entry %d gained ai from legacy fixture", i)
		}
	}
}

func TestValidateEntryAIValues(t *testing.T) {
	cases := []struct {
		name string
		ai   *EntryAI
		ok   bool
	}{
		{"nil", nil, true},
		{"sample", aiSample(), true},
		{"empty template", &EntryAI{Points: &AIPoints{}}, true},
		{"bad worth", &EntryAI{Worth: aiStrPtr("x")}, false},
		{"bad tag", &EntryAI{Tags: []string{"nope"}}, false},
		{"dup tag", &EntryAI{Tags: []string{"sport", "sport"}}, false},
		{"points range", &EntryAI{Points: &AIPoints{Novelty: aiIntPtr(5)}}, false},
		{"negative minutes", &EntryAI{Parts: []AIPart{{Minutes: aiFloatPtr(-1)}}}, false},
		{"null minutes ok", &EntryAI{Mixed: true, Parts: []AIPart{{Minutes: nil}}}, true},
		{"bad kind", &EntryAI{Achievement: &AIAchievement{Text: "x", Kind: "nope", Stars: 2}}, false},
		{"stars range", &EntryAI{Achievement: &AIAchievement{Text: "x", Kind: "milestone", Stars: 5}}, false},
		{"stars zero", &EntryAI{Achievement: &AIAchievement{Text: "x", Kind: "closure", Stars: 0}}, false},
	}
	for _, c := range cases {
		got := ValidateEntryAI(c.ai) == ""
		if got != c.ok {
			t.Errorf("%s: valid=%v want %v (reason %q)", c.name, got, c.ok, ValidateEntryAI(c.ai))
		}
	}
}
