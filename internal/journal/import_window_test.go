package journal

import (
	"reflect"
	"strings"
	"testing"
)

func countString(list []string, s string) int {
	n := 0
	for _, v := range list {
		if v == s {
			n++
		}
	}
	return n
}

func containsString(list []string, s string) bool { return countString(list, s) > 0 }

func entryByID(t *testing.T, entries []Entry, id string) Entry {
	t.Helper()
	for _, e := range entries {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("entry %q missing in %v", id, entryIDs(entries))
	return Entry{}
}

func TestEncodeBackupExportedAtEqualsLastBackupAt(t *testing.T) {
	deps := fixedDeps(10100)
	st := FreshState(deps)
	st.Entries = []Entry{testEntry("a", 10, 20, "x")}
	parsed, err := decodeJSONAny(EncodeBackup(st, 4242, []any{}))
	mustNoErr(t, err)
	obj, _ := parsed.(map[string]any)
	if obj == nil {
		t.Fatal("backup is not an object")
	}
	exportedAt, ok := numVal(obj["exportedAt"])
	if !ok || exportedAt != 4242 {
		t.Errorf("exportedAt = %q, want 4242", obj["exportedAt"])
	}
	lastBackupAt, ok := numVal(obj["lastBackupAt"])
	if !ok || lastBackupAt != 4242 {
		t.Errorf("lastBackupAt = %q, want 4242", obj["lastBackupAt"])
	}
}

func TestDecodeRejectsTechnicalLogs(t *testing.T) {
	for _, text := range []string{
		`{"format":"technical-logs/v1","schemaVersion":4}`,
		`{"format":"technical-logs/v1","schemaVersion":99}`,
	} {
		_, err := DecodeBackup(text)
		mustErrContains(t, err, "logów")
		mustErrContains(t, err, "nie jest kopią interwałów")
	}
}

func TestWindowRenameSplitMerge(t *testing.T) {
	deps := fixedDeps(10200)
	local := FreshState(deps)
	local.Entries = []Entry{
		testEntry("a", 100, 200, "stara"),
		testEntry("b", 300, 400, "b"),
		testEntry("c", 500, 600, "c"),
		testEntry("d", 700, 800, "d"),
	}
	local.Editor = strPtrCopy("b")

	source := FreshState(deps)
	source.Entries = []Entry{
		testEntry("a", 100, 200, "nowa"),
		testEntry("b1", 300, 350, "b cz. 1"),
		testEntry("b2", 350, 400, "b cz. 2"),
		testEntry("c", 500, 800, "c+d"),
	}
	packet, err := DecodeBackup(EncodeBackup(source, 1000, []any{}))
	mustNoErr(t, err)

	plan, err := PlanImport(local, packet)
	mustNoErr(t, err)
	if plan.ExportInstant != 1000 {
		t.Errorf("ExportInstant = %v, want 1000", plan.ExportInstant)
	}
	if len(plan.Conflicts) != 0 {
		t.Errorf("Conflicts = %d, want 0 (%+v)", len(plan.Conflicts), plan.Conflicts)
	}
	if !idsEqual(plan.Removals, []string{"b", "d"}) {
		t.Errorf("Removals = %v, want [b d]", plan.Removals)
	}

	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if ids := entryIDs(next.Entries); !idsEqual(ids, []string{"c", "b2", "b1", "a"}) {
		t.Errorf("entries = %v, want [c b2 b1 a]", ids)
	}
	if got := entryByID(t, next.Entries, "a").Note; got != "nowa" {
		t.Errorf("a note = %q, want %q", got, "nowa")
	}
	if got := entryByID(t, next.Entries, "c").End; got != 800 {
		t.Errorf("c End = %v, want 800", got)
	}
	if next.LocalTransfer == nil || !containsString(next.LocalTransfer.Deleted, "b") || !containsString(next.LocalTransfer.Deleted, "d") {
		t.Errorf("Deleted = %+v, want b and d tombstoned", next.LocalTransfer)
	}
	if next.Editor != nil {
		t.Errorf("Editor = %q, want nil (pointed at removed b)", *next.Editor)
	}
}

func TestWindowProtectedPostExportEntryKept(t *testing.T) {
	deps := fixedDeps(10300)
	local := FreshState(deps)
	local.Entries = []Entry{
		testEntry("old", 100, 200, "stary"),
		testEntry("fresh", 1100, 1200, "świeży"),
	}
	source := FreshState(deps)
	source.Entries = []Entry{testEntry("x", 150, 250, "x")}
	packet, err := DecodeBackup(EncodeBackup(source, 1000, []any{}))
	mustNoErr(t, err)

	plan, err := PlanImport(local, packet)
	mustNoErr(t, err)
	if !idsEqual(plan.Removals, []string{"old"}) {
		t.Errorf("Removals = %v, want [old] only", plan.Removals)
	}

	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if ids := entryIDs(next.Entries); !idsEqual(ids, []string{"fresh", "x"}) {
		t.Errorf("entries = %v, want [fresh x]", ids)
	}
	if got := entryByID(t, next.Entries, "fresh").Note; got != "świeży" {
		t.Errorf("fresh note = %q, want %q", got, "świeży")
	}
	if next.LocalTransfer != nil && containsString(next.LocalTransfer.Deleted, "fresh") {
		t.Error("fresh must not be tombstoned")
	}
}

func TestWindowLocallyEditedAfterExportConflicts(t *testing.T) {
	deps := fixedDeps(10400)
	localEntry := testEntry("e", 100, 200, "lokalna")
	localEntry.UpdatedAt = float64Ptr(1500)
	local := FreshState(deps)
	local.Entries = []Entry{localEntry}

	source := FreshState(deps)
	source.Entries = []Entry{testEntry("e", 100, 200, "z pliku")}
	packet, err := DecodeBackup(EncodeBackup(source, 1000, []any{}))
	mustNoErr(t, err)

	plan, err := PlanImport(local, packet)
	mustNoErr(t, err)
	if len(plan.Conflicts) != 1 {
		t.Fatalf("Conflicts = %d, want 1", len(plan.Conflicts))
	}
	if plan.ProtectedConflicts != 1 {
		t.Errorf("ProtectedConflicts = %d, want 1", plan.ProtectedConflicts)
	}
	if len(plan.Removals) != 0 {
		t.Errorf("Removals = %v, want empty", plan.Removals)
	}

	if _, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{}); err == nil {
		t.Fatal("resolve without a choice must error")
	}
	kept, err := ResolveImport(local, packet, ImportChoices{Entries: map[string]EntryChoice{"e": EntryKeepLocal}}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if got := entryByID(t, kept.Entries, "e").Note; got != "lokalna" {
		t.Errorf("keep-local note = %q, want %q", got, "lokalna")
	}
	taken, err := ResolveImport(local, packet, ImportChoices{Entries: map[string]EntryChoice{"e": EntryTakeIncoming}}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if got := entryByID(t, taken.Entries, "e").Note; got != "z pliku" {
		t.Errorf("take-incoming note = %q, want %q", got, "z pliku")
	}
}

func TestTimerAdoptionOntoJournalWithoutTimer(t *testing.T) {
	deps := fixedDeps(10500)
	local := FreshState(deps)
	local.Entries = []Entry{testEntry("p", 1100, 1200, "lokalny")}
	local.Editor = strPtrCopy("p")

	source := FreshState(deps)
	source.Entries = []Entry{testEntry("q", 100, 200, "q")}
	source.Session = &Session{Start: 5}
	source.Current = &Running{Start: 9}
	packet, err := DecodeBackup(EncodeBackup(source, 1000, []any{}))
	mustNoErr(t, err)

	plan, err := PlanImport(local, packet)
	mustNoErr(t, err)
	if !plan.AdoptTimer {
		t.Error("AdoptTimer = false, want true")
	}
	if !plan.IncomingRunning || plan.IncomingCurrentStart != 9 || plan.IncomingSessionStart != 5 {
		t.Errorf("incoming timer fields = running %v starts %v/%v, want true 9/5",
			plan.IncomingRunning, plan.IncomingCurrentStart, plan.IncomingSessionStart)
	}

	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if next.Session == nil || next.Session.Start != 5 {
		t.Errorf("Session = %+v, want start 5", next.Session)
	}
	if next.Current == nil || next.Current.Start != 9 {
		t.Errorf("Current = %+v, want start 9", next.Current)
	}
	if next.Editor != nil {
		t.Errorf("Editor = %q, want nil after adoption", *next.Editor)
	}
	if next.LocalTransfer == nil || countString(next.LocalTransfer.Receipts, "takeover:5:9") != 1 {
		t.Errorf("Receipts = %+v, want exactly one takeover:5:9", next.LocalTransfer)
	}
	if ids := entryIDs(next.Entries); !idsEqual(ids, []string{"p", "q"}) {
		t.Errorf("entries = %v, want [p q]", ids)
	}
}

func TestTimerKeptLocalWhenBothRunning(t *testing.T) {
	deps := fixedDeps(10600)
	local := FreshState(deps)
	local.Entries = []Entry{testEntry("p", 1100, 1200, "lokalny")}
	local.Session = &Session{Start: 1}
	local.Current = &Running{Start: 3}

	source := FreshState(deps)
	source.Entries = []Entry{testEntry("q", 100, 200, "q")}
	source.Session = &Session{Start: 5}
	source.Current = &Running{Start: 9}
	packet, err := DecodeBackup(EncodeBackup(source, 1000, []any{}))
	mustNoErr(t, err)

	plan, err := PlanImport(local, packet)
	mustNoErr(t, err)
	if plan.AdoptTimer {
		t.Error("AdoptTimer = true, want false (local running)")
	}

	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if next.Current == nil || next.Current.Start != 3 {
		t.Errorf("Current = %+v, want local start 3", next.Current)
	}
	if next.Session == nil || next.Session.Start != 1 {
		t.Errorf("Session = %+v, want local start 1", next.Session)
	}
	if next.LocalTransfer != nil {
		for _, r := range next.LocalTransfer.Receipts {
			if strings.HasPrefix(r, "takeover:") {
				t.Errorf("unexpected takeover receipt %q", r)
			}
		}
	}
}

func TestTimerAdoptionOnlyRetry(t *testing.T) {
	deps := fixedDeps(10700)
	local := FreshState(deps)
	local.Entries = []Entry{testEntry("p", 100, 200, "oryginalna")}
	local.Session = &Session{Start: 1}
	local.Current = &Running{Start: 3}

	source := FreshState(deps)
	source.Entries = []Entry{testEntry("p", 100, 200, "z pliku")}
	source.Session = &Session{Start: 5}
	source.Current = &Running{Start: 9}
	packet, err := DecodeBackup(EncodeBackup(source, 1000, []any{}))
	mustNoErr(t, err)

	// First import while local is running: entries merge, timer stays local.
	first, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if first.Current == nil || first.Current.Start != 3 {
		t.Fatalf("first Current = %+v, want local start 3", first.Current)
	}
	if first.LocalTransfer == nil || countString(first.LocalTransfer.Receipts, packet.Digest) != 1 {
		t.Fatalf("first Receipts = %+v, want one digest receipt", first.LocalTransfer)
	}

	// Local timer stops; an entry is edited locally after the first import.
	second := first
	second.Current = nil
	second.Session = &Session{Start: 1, End: float64Ptr(250)}
	edited := append([]Entry{}, first.Entries...)
	for i := range edited {
		if edited[i].ID == "p" {
			edited[i].Note = "lokalna poprawka"
		}
	}
	second.Entries = edited

	plan, err := PlanImport(second, packet)
	mustNoErr(t, err)
	if !plan.Repeated || !plan.AdoptTimer {
		t.Fatalf("plan Repeated/AdoptTimer = %v/%v, want true/true", plan.Repeated, plan.AdoptTimer)
	}
	adopted, err := ResolveImport(second, packet, ImportChoices{}, ImportMerge, 20, Deps{})
	mustNoErr(t, err)
	if got := entryByID(t, adopted.Entries, "p").Note; got != "lokalna poprawka" {
		t.Errorf("p note = %q, want local edit kept %q", got, "lokalna poprawka")
	}
	if adopted.Current == nil || adopted.Current.Start != 9 {
		t.Errorf("adopted Current = %+v, want start 9", adopted.Current)
	}
	if adopted.Session == nil || adopted.Session.Start != 5 {
		t.Errorf("adopted Session = %+v, want start 5", adopted.Session)
	}
	if adopted.LocalTransfer == nil || countString(adopted.LocalTransfer.Receipts, "takeover:5:9") != 1 {
		t.Errorf("Receipts = %+v, want exactly one takeover:5:9", adopted.LocalTransfer)
	}
	if adopted.LocalTransfer == nil || countString(adopted.LocalTransfer.Receipts, packet.Digest) != 1 {
		t.Errorf("Receipts = %+v, digest must not be duplicated", adopted.LocalTransfer)
	}

	// Third retry: takeover receipt recorded, so adoption no longer fires.
	third := adopted
	third.Current = nil
	plan3, err := PlanImport(third, packet)
	mustNoErr(t, err)
	if plan3.AdoptTimer {
		t.Error("AdoptTimer = true, want false (takeover already recorded)")
	}
	noop, err := ResolveImport(third, packet, ImportChoices{}, ImportMerge, 30, Deps{})
	mustNoErr(t, err)
	if noop.Current != nil {
		t.Errorf("Current = %+v, want nil (no-op retry)", noop.Current)
	}
	if got := entryByID(t, noop.Entries, "p").Note; got != "lokalna poprawka" {
		t.Errorf("p note = %q, want %q", got, "lokalna poprawka")
	}
}

func TestInvalidAdoptedPairRejected(t *testing.T) {
	deps := fixedDeps(10800)
	local := FreshState(deps)
	local.Entries = []Entry{testEntry("a", 10, 20, "x")}
	before := local

	end := 110.0
	incoming := FreshState(deps)
	incoming.Entries = []Entry{testEntry("b", 30, 40, "y")}
	incoming.Session = &Session{Start: 5, End: &end}
	incoming.Current = &Running{Start: 9}
	packet := BackupPacket{Incoming: incoming, Digest: "digest-invalid-pair", Legacy: false}

	_, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustErrContains(t, err, "bieżący interwał")
	if local.Current != nil || local.Session != nil {
		t.Error("local timer mutated by rejected adoption")
	}
	if len(local.Entries) != 1 || local.Entries[0].Note != "x" {
		t.Errorf("local entries mutated: %+v", local.Entries)
	}
	if !reflect.DeepEqual(local, before) {
		t.Error("local state mutated by failed resolve")
	}
}

func TestWindowLegacyFallbackExportInstant(t *testing.T) {
	deps := fixedDeps(10900)

	// LastBackupAt fallback: E = 100.
	local := FreshState(deps)
	local.Entries = []Entry{
		testEntry("e50", 10, 50, "do usunięcia"),
		testEntry("e150", 110, 150, "zostaje"),
	}
	incoming := FreshState(deps)
	incoming.Entries = []Entry{testEntry("x", 10, 20, "x")}
	incoming.LastBackupAt = float64Ptr(100)
	packet := BackupPacket{Incoming: incoming, Digest: "digest-legacy-1", Legacy: true}

	plan, err := PlanImport(local, packet)
	mustNoErr(t, err)
	if plan.ExportInstant != 100 {
		t.Errorf("ExportInstant = %v, want 100 (LastBackupAt fallback)", plan.ExportInstant)
	}
	if !idsEqual(plan.Removals, []string{"e50"}) {
		t.Errorf("Removals = %v, want [e50]", plan.Removals)
	}
	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if ids := entryIDs(next.Entries); !idsEqual(ids, []string{"e150", "x"}) {
		t.Errorf("entries = %v, want [e150 x]", ids)
	}

	// Max incoming End fallback: E = 80.
	local2 := FreshState(deps)
	local2.Entries = []Entry{
		testEntry("l50", 10, 50, "do usunięcia"),
		testEntry("l100", 90, 100, "zostaje"),
	}
	incoming2 := FreshState(deps)
	incoming2.Entries = []Entry{testEntry("y", 0, 80, "y")}
	packet2 := BackupPacket{Incoming: incoming2, Digest: "digest-legacy-2", Legacy: true}

	plan2, err := PlanImport(local2, packet2)
	mustNoErr(t, err)
	if plan2.ExportInstant != 80 {
		t.Errorf("ExportInstant = %v, want 80 (max End fallback)", plan2.ExportInstant)
	}
	if !idsEqual(plan2.Removals, []string{"l50"}) {
		t.Errorf("Removals = %v, want [l50]", plan2.Removals)
	}
	next2, err := ResolveImport(local2, packet2, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if ids := entryIDs(next2.Entries); !idsEqual(ids, []string{"l100", "y"}) {
		t.Errorf("entries = %v, want [l100 y]", ids)
	}
}

func TestWindowClassificationsOfRemovedEntriesDropped(t *testing.T) {
	deps := fixedDeps(11000)
	local := FreshState(deps)
	gone := testEntry("gone", 100, 200, "do usunięcia")
	kept := testEntry("kept", 300, 400, "zostaje")
	local.Entries = []Entry{gone, kept}
	local.Collections.Clusters = []Cluster{newTestCluster("c1", deps)}
	local.Collections.Classifications = []Assignment{
		{ID: "gone", Kind: "single", Origin: "manual", EntryRevision: gone.RevisionID, ClusterIDs: []string{"c1"}, RevisionID: "a-gone"},
		{ID: "kept", Kind: "single", Origin: "manual", EntryRevision: kept.RevisionID, ClusterIDs: []string{"c1"}, RevisionID: "a-kept"},
	}

	source := FreshState(deps)
	source.Entries = []Entry{testEntry("kept", 300, 400, "zostaje")}
	packet, err := DecodeBackup(EncodeBackup(source, 1000, []any{}))
	mustNoErr(t, err)

	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if ids := entryIDs(next.Entries); !idsEqual(ids, []string{"kept"}) {
		t.Fatalf("entries = %v, want [kept]", ids)
	}
	if len(next.Collections.Classifications) != 1 || next.Collections.Classifications[0].ID != "kept" {
		t.Errorf("Classifications = %+v, want only kept", next.Collections.Classifications)
	}
	if len(next.Collections.Clusters) != 1 || next.Collections.Clusters[0].ID != "c1" {
		t.Errorf("Clusters = %+v, want c1 preserved", next.Collections.Clusters)
	}
}

func TestWindowSecondIdenticalImportIsNoOp(t *testing.T) {
	deps := fixedDeps(11100)
	local := FreshState(deps)
	local.Entries = []Entry{
		testEntry("a", 100, 200, "stara"),
		testEntry("b", 300, 400, "b"),
	}
	source := FreshState(deps)
	source.Entries = []Entry{
		testEntry("a", 100, 200, "nowa"),
		testEntry("c", 500, 600, "c"),
	}
	packet, err := DecodeBackup(EncodeBackup(source, 1000, []any{}))
	mustNoErr(t, err)

	first, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	plan, err := PlanImport(first, packet)
	mustNoErr(t, err)
	if !plan.Repeated {
		t.Fatal("second import should be planned as repeated")
	}
	second, err := ResolveImport(first, packet, ImportChoices{}, ImportMerge, 20, Deps{})
	mustNoErr(t, err)
	if !reflect.DeepEqual(second.Entries, first.Entries) {
		t.Errorf("entries changed: %v vs %v", entryIDs(first.Entries), entryIDs(second.Entries))
	}
	if !reflect.DeepEqual(second.LocalTransfer.Deleted, first.LocalTransfer.Deleted) {
		t.Errorf("Deleted changed: %v vs %v", first.LocalTransfer.Deleted, second.LocalTransfer.Deleted)
	}
	if !reflect.DeepEqual(second.LocalTransfer.Receipts, first.LocalTransfer.Receipts) {
		t.Errorf("Receipts changed: %v vs %v", first.LocalTransfer.Receipts, second.LocalTransfer.Receipts)
	}
}

// A base-set entry that is present locally but also tombstoned has its
// incoming copy skipped; the window rule then removes the local entry and
// the plan must count it as a removal (and clear the editor).
func TestWindowTombstonedBaseEntryCountedAsRemoval(t *testing.T) {
	deps := fixedDeps(11200)
	local := FreshState(deps)
	local.Entries = []Entry{testEntry("ghost", 100, 200, "lokalny")}
	local.LocalTransfer = &LocalTransfer{Deleted: []string{"ghost"}}
	local.Editor = strPtrCopy("ghost")

	source := FreshState(deps)
	source.Entries = []Entry{testEntry("ghost", 100, 200, "z pliku")}

	packet, err := DecodeBackup(EncodeBackup(source, 1000, []any{}))
	mustNoErr(t, err)
	plan, err := PlanImport(local, packet)
	mustNoErr(t, err)
	if plan.Skipped != 1 {
		t.Errorf("Skipped = %d, want 1", plan.Skipped)
	}
	if !containsString(plan.Removals, "ghost") {
		t.Errorf("Removals = %v, want ghost counted", plan.Removals)
	}
	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if len(next.Entries) != 0 {
		t.Errorf("entries = %v, want empty", entryIDs(next.Entries))
	}
	if next.Editor != nil {
		t.Errorf("editor = %q, want nil", *next.Editor)
	}
	if got := countString(next.LocalTransfer.Deleted, "ghost"); got != 1 {
		t.Errorf("tombstone count = %d, want 1", got)
	}
}

// A takeover receipt for a (sessionStart, currentStart) pair suppresses
// re-adoption of that same pair from any later packet, not only from a
// repeated packet. Entries still merge per the window rule.
func TestTakeoverReceiptSuppressesReadoptionFromOtherPacket(t *testing.T) {
	deps := fixedDeps(11300)
	local := FreshState(deps)
	local.Entries = []Entry{testEntry("p", 1100, 1200, "lokalny")}

	sourceA := FreshState(deps)
	sourceA.Entries = []Entry{testEntry("q", 100, 200, "q")}
	sourceA.Session = &Session{Start: 5}
	sourceA.Current = &Running{Start: 9}
	packetA, err := DecodeBackup(EncodeBackup(sourceA, 1000, []any{}))
	mustNoErr(t, err)

	adopted, err := ResolveImport(local, packetA, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if adopted.Current == nil || adopted.Current.Start != 9 {
		t.Fatalf("after A Current = %+v, want adopted start 9", adopted.Current)
	}
	if adopted.LocalTransfer == nil || countString(adopted.LocalTransfer.Receipts, "takeover:5:9") != 1 {
		t.Fatalf("after A Receipts = %+v, want one takeover:5:9", adopted.LocalTransfer)
	}

	// Local session ended: no timer, but the receipts survive.
	ended := adopted
	ended.Current = nil
	ended.Session = nil

	// A new packet with the same timer pair but different content/digest.
	sourceB := FreshState(deps)
	sourceB.Entries = []Entry{testEntry("r", 300, 400, "r")}
	sourceB.Session = &Session{Start: 5}
	sourceB.Current = &Running{Start: 9}
	packetB, err := DecodeBackup(EncodeBackup(sourceB, 1000, []any{}))
	mustNoErr(t, err)
	if packetB.Digest == packetA.Digest {
		t.Fatal("packet B digest must differ from packet A")
	}

	plan, err := PlanImport(ended, packetB)
	mustNoErr(t, err)
	if plan.Repeated {
		t.Error("plan Repeated = true, want false for a new packet")
	}
	if plan.AdoptTimer {
		t.Error("AdoptTimer = true, want false (takeover receipt already recorded)")
	}

	next, err := ResolveImport(ended, packetB, ImportChoices{}, ImportMerge, 20, Deps{})
	mustNoErr(t, err)
	if next.Current != nil || next.Session != nil {
		t.Errorf("timer = session %+v current %+v, want nil/nil (not re-adopted)", next.Session, next.Current)
	}
	// Window merge unaffected: base q absent from B is removed, protected
	// p is kept, r is added.
	if ids := entryIDs(next.Entries); !idsEqual(ids, []string{"p", "r"}) {
		t.Errorf("entries = %v, want [p r]", ids)
	}
	if next.LocalTransfer == nil || countString(next.LocalTransfer.Receipts, "takeover:5:9") != 1 {
		t.Errorf("Receipts = %+v, want takeover:5:9 still exactly once", next.LocalTransfer)
	}
	if next.LocalTransfer == nil || countString(next.LocalTransfer.Receipts, packetB.Digest) != 1 {
		t.Errorf("Receipts = %+v, want one digest receipt for packet B", next.LocalTransfer)
	}
}

// exportedAt <= 0 counts as absent: the window falls back to lastBackupAt.
func TestWindowExportedAtZeroFallsBackToLastBackupAt(t *testing.T) {
	deps := fixedDeps(11400)
	local := FreshState(deps)
	local.Entries = []Entry{
		testEntry("e50", 10, 50, "do usunięcia"),
		testEntry("e150", 110, 150, "zostaje"),
	}
	incoming := FreshState(deps)
	incoming.Entries = []Entry{testEntry("x", 10, 20, "x")}
	incoming.ExportedAt = float64Ptr(0)
	incoming.LastBackupAt = float64Ptr(100)
	packet := BackupPacket{Incoming: incoming, Digest: "digest-exported-at-zero", Legacy: true}

	plan, err := PlanImport(local, packet)
	mustNoErr(t, err)
	if plan.ExportInstant != 100 {
		t.Errorf("ExportInstant = %v, want 100 (LastBackupAt fallback)", plan.ExportInstant)
	}
	if !idsEqual(plan.Removals, []string{"e50"}) {
		t.Errorf("Removals = %v, want [e50]", plan.Removals)
	}
	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 10, Deps{})
	mustNoErr(t, err)
	if ids := entryIDs(next.Entries); !idsEqual(ids, []string{"e150", "x"}) {
		t.Errorf("entries = %v, want [e150 x]", ids)
	}
}
