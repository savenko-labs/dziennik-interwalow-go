package journal

import (
	"reflect"
	"strings"
	"testing"
)

func exchangeFixture() (State, State, BackupPacket) {
	deps := fixedDeps(1000)
	local := FreshState(deps)
	// UpdatedAt past the packet export instant (100) keeps "a" in the
	// protected set, so the window rule leaves it a real conflict.
	localA := testEntry("a", 10, 20, "stara")
	localA.UpdatedAt = float64Ptr(150)
	local.Entries = []Entry{localA}
	local.Editor = strPtrCopy("a")
	local.Session = &Session{Start: 1}
	local.Current = &Running{Start: 3}

	source := FreshState(deps)
	source.Entries = []Entry{
		testEntry("a", 10, 20, "nowa"),
		testEntry("b", 30, 40, "dodana"),
	}
	source.Session = &Session{Start: 5}
	source.Current = &Running{Start: 9}

	packet, err := DecodeBackup(EncodeBackup(source, 100, []any{}))
	if err != nil {
		panic(err)
	}
	return local, source, packet
}

func strPtrCopy(s string) *string { v := s; return &v }

func TestImportConflictBothSidesAndUnresolved(t *testing.T) {
	local, _, packet := exchangeFixture()
	plan, err := PlanImport(local, packet)
	mustNoErr(t, err)
	if len(plan.Conflicts) != 1 {
		t.Fatalf("conflicts = %d, want 1", len(plan.Conflicts))
	}
	before := local
	if _, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 1, Deps{}); err == nil {
		t.Fatal("unresolved conflict must error")
	}
	if !reflect.DeepEqual(local, before) {
		t.Error("local state mutated by failed resolve")
	}
	for _, side := range []string{"local", "incoming"} {
		next, err := ResolveImport(local, packet, ImportChoices{Entries: map[string]EntryChoice{"a": EntryChoice(side)}}, ImportMerge, 1, Deps{})
		mustNoErr(t, err)
		if len(next.Entries) != 2 {
			t.Fatalf("%s: entries = %d, want 2", side, len(next.Entries))
		}
		wantNote := "stara"
		if side == "incoming" {
			wantNote = "nowa"
		}
		found := false
		for _, e := range next.Entries {
			if e.ID == "a" {
				found = true
				if e.Note != wantNote {
					t.Errorf("%s: note = %q, want %q", side, e.Note, wantNote)
				}
			}
		}
		if !found {
			t.Errorf("%s: entry a missing", side)
		}
		if next.Editor == nil || *next.Editor != "a" {
			t.Error("editor must be preserved")
		}
		if next.Current == nil || next.Current.Start != 3 {
			t.Error("current must be preserved")
		}
	}
}

func TestImportRepeatIsNoOp(t *testing.T) {
	local, _, packet := exchangeFixture()
	next, err := ResolveImport(local, packet, ImportChoices{Entries: map[string]EntryChoice{"a": EntryTakeIncoming}}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	// Simulate a later edit, then re-import the same packet: receipts win.
	later := next
	later.Entries = append([]Entry{}, next.Entries...)
	for i := range later.Entries {
		if later.Entries[i].ID == "a" {
			later.Entries[i].Note = "następna poprawka"
		}
	}
	again, err := ResolveImport(later, packet, ImportChoices{}, ImportMerge, 2, Deps{})
	mustNoErr(t, err)
	for _, e := range again.Entries {
		if e.ID == "a" && e.Note != "następna poprawka" {
			t.Errorf("repeated import changed note to %q", e.Note)
		}
	}
}

func TestDigestStableAcrossReformatting(t *testing.T) {
	_, source, packet := exchangeFixture()
	text := EncodeBackup(source, 100, []any{})
	// Reformat with extra whitespace: canonical digest must not change.
	spaced := strings.ReplaceAll(text, "\n", "\n    ")
	again, err := DecodeBackup(spaced)
	mustNoErr(t, err)
	if again.Digest != packet.Digest {
		t.Errorf("digest changed after reformat: %s vs %s", again.Digest, packet.Digest)
	}
	plan, err := PlanImport(source, again)
	mustNoErr(t, err)
	if len(plan.Conflicts) != 0 {
		t.Errorf("reformatted import conflicts = %d, want 0", len(plan.Conflicts))
	}
}

func TestTombstoneSkipDesktopSnapshotAndStrip(t *testing.T) {
	_, source, packet := exchangeFixture()
	deps := fixedDeps(2000)
	state := FreshState(deps)
	state.LocalTransfer = &LocalTransfer{Deleted: []string{"b"}}
	next, err := ResolveImport(state, packet, ImportChoices{}, ImportMergeDesktop, 200, Deps{})
	mustNoErr(t, err)
	if ids := entryIDs(next.Entries); !idsEqual(ids, []string{"a"}) {
		t.Fatalf("entries = %v, want [a]", ids)
	}
	if next.LocalTransfer == nil || next.LocalTransfer.Snapshot == nil {
		t.Fatal("desktop snapshot missing")
	}
	if next.LocalTransfer.Snapshot.Current == nil || next.LocalTransfer.Snapshot.Current.Start != 9 {
		t.Error("snapshot.current should be source current")
	}
	if next.LocalTransfer.LastImportAt == nil || *next.LocalTransfer.LastImportAt != 200 {
		t.Error("lastImportAt should be 200")
	}
	encoded := EncodeBackup(next, 300, []any{})
	parsed, err := decodeJSONAny(encoded)
	mustNoErr(t, err)
	obj, _ := parsed.(map[string]any)
	if _, present := obj["localTransfer"]; present {
		t.Error("localTransfer must be stripped from backup")
	}
	// Untrusted localTransfer in a file is dropped from the incoming state.
	untrustedObj := GenericFromState(source)
	untrustedObj["localTransfer"] = map[string]any{"receipts": []any{packet.Digest}}
	untrustedText := marshalPrettyNoEscape(untrustedObj)
	untrusted, err := DecodeBackup(untrustedText)
	mustNoErr(t, err)
	if untrusted.Incoming.LocalTransfer != nil {
		t.Error("incoming localTransfer should be stripped")
	}
	_ = source
}

func TestDesktopSnapshotAtNullWhenLastBackupAtNull(t *testing.T) {
	deps := fixedDeps(21000)
	source := FreshState(deps)
	source.Entries = []Entry{testEntry("a", 10, 20, "x")}
	source.Current = &Running{Start: 30}
	// LastBackupAt stays nil, as in a JS packet from a never-backed-up journal.
	packet := BackupPacket{Incoming: source, Digest: "digest-null-at", Legacy: false}
	next, err := ResolveImport(FreshState(deps), packet, ImportChoices{}, ImportMergeDesktop, 5, Deps{})
	mustNoErr(t, err)
	if next.LocalTransfer == nil || next.LocalTransfer.Snapshot == nil {
		t.Fatal("snapshot missing")
	}
	if next.LocalTransfer.Snapshot.At != nil {
		t.Fatalf("snapshot.at = %v, want nil (JS null)", *next.LocalTransfer.Snapshot.At)
	}
	// Marshal keeps an explicit null (no omitempty, never 0).
	generic := GenericFromState(next)
	lt, _ := generic["localTransfer"].(map[string]any)
	snap, _ := lt["snapshot"].(map[string]any)
	atVal, present := snap["at"]
	if !present {
		t.Fatal("snapshot.at key missing after marshal")
	}
	if atVal != nil {
		t.Errorf("snapshot.at marshaled as %v, want null", atVal)
	}
	// And a value preserved through resolve keeps its value (copied pointer).
	source2 := FreshState(deps)
	source2.Entries = []Entry{testEntry("a", 10, 20, "x")}
	source2.LastBackupAt = float64Ptr(777)
	packet2 := BackupPacket{Incoming: source2, Digest: "digest-with-at", Legacy: false}
	next2, err := ResolveImport(FreshState(deps), packet2, ImportChoices{}, ImportMergeDesktop, 6, Deps{})
	mustNoErr(t, err)
	if next2.LocalTransfer.Snapshot.At == nil || *next2.LocalTransfer.Snapshot.At != 777 {
		t.Errorf("snapshot.at = %v, want 777", next2.LocalTransfer.Snapshot.At)
	}
	if next2.LocalTransfer.Snapshot.At == source2.LastBackupAt {
		t.Error("snapshot.at must be a copy, not alias the packet field")
	}
}

func TestRecoverRules(t *testing.T) {
	_, source, packet := exchangeFixture()
	deps := fixedDeps(3000)
	next, err := ResolveImport(FreshState(deps), packet, ImportChoices{}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	// Merge onto a journal without a running measurement adopts the pair.
	if next.Current == nil || next.Current.Start != source.Current.Start {
		t.Error("merge should adopt source current")
	}
	if next.Session == nil || next.Session.Start != source.Session.Start {
		t.Error("merge should adopt source session")
	}
	recovered, err := ResolveImport(FreshState(deps), packet, ImportChoices{}, ImportRecover, 1, Deps{})
	mustNoErr(t, err)
	if recovered.Current == nil || recovered.Current.Start != source.Current.Start {
		t.Error("recover should adopt source current")
	}
	// desktop+recover is unrepresentable: ImportMode has exactly one value.
}

func TestLegacyVersionsAndSchemaPrecedence(t *testing.T) {
	_, source, _ := exchangeFixture()
	// v1 via version alias, entries without tag.
	legacyObj := GenericFromState(source)
	delete(legacyObj, "schemaVersion")
	legacyObj["version"] = jsonNumber(1)
	entries, _ := legacyObj["entries"].([]any)
	for _, eRaw := range entries {
		delete(eRaw.(map[string]any), "tag")
	}
	packet, err := DecodeBackup(marshalStringNoEscape(legacyObj))
	mustNoErr(t, err)
	if ids := entryIDs(packet.Incoming.Entries); !idsEqual(ids, []string{"a", "b"}) {
		t.Errorf("legacy ids = %v", ids)
	}
	if !packet.Legacy {
		t.Error("v1 packet should be legacy")
	}
	// schemaVersion beats version.
	bothObj := GenericFromState(source)
	bothObj["version"] = jsonNumber(1)
	packet2, err := DecodeBackup(marshalStringNoEscape(bothObj))
	mustNoErr(t, err)
	if packet2.Legacy {
		t.Error("schemaVersion 4 must win over version 1")
	}
	// v8 rejected.
	badObj := GenericFromState(source)
	badObj["schemaVersion"] = jsonNumber(8)
	_, err = DecodeBackup(marshalStringNoEscape(badObj))
	mustErrContains(t, err, "Nieobsługiwana wersja")
}

func TestTruncatedVsSyntaxMessages(t *testing.T) {
	deps := fixedDeps(4000)
	st := FreshState(deps)
	st.Entries = []Entry{testEntry("long", 10, 20, strings.Repeat("ą", 22000))}
	full := EncodeBackup(st, 100, []any{})
	truncatedInputs := []string{
		full[:20000],
		full[:1300],
		full[:len(full)-1],
		`{"schemaVersion":`,
		`{"note":"\u0`,
	}
	for _, input := range truncatedInputs {
		_, err := DecodeBackup(input)
		mustErrContains(t, err, "Kopia jest prawdopodobnie ucięta")
	}
	malformed := []string{
		`{"entries":[1,]}`,
		`{"note":"\q"}`,
		`{"note":"\u0Z"}`,
		``,
	}
	for _, input := range malformed {
		_, err := DecodeBackup(input)
		mustErrContains(t, err, "Nieprawidłowa składnia JSON")
	}
	decoded, err := DecodeBackup(full)
	mustNoErr(t, err)
	if decoded.Incoming.Entries[0].Note == "" {
		t.Error("full long note should decode")
	}
	if len([]rune(decoded.Incoming.Entries[0].Note)) != 22000 {
		t.Errorf("note runes = %d", len([]rune(decoded.Incoming.Entries[0].Note)))
	}
}

func TestEncodeBackupDeletedEntriesFallback(t *testing.T) {
	deps := fixedDeps(5000)
	st := FreshState(deps)
	st.Entries = []Entry{testEntry("a", 10, 20, "x")}
	st.DeletedEntries = []string{"gone"}
	parsed, err := decodeJSONAny(EncodeBackup(st, 1, []any{}))
	mustNoErr(t, err)
	obj, _ := parsed.(map[string]any)
	deleted, _ := obj["deletedEntries"].([]any)
	if len(deleted) != 1 || deleted[0] != "gone" {
		t.Errorf("deletedEntries = %v", obj["deletedEntries"])
	}
	// localTransfer.deleted wins when present.
	st.LocalTransfer = &LocalTransfer{Deleted: []string{"lt-gone"}}
	parsed2, err := decodeJSONAny(EncodeBackup(st, 1, []any{}))
	mustNoErr(t, err)
	obj2, _ := parsed2.(map[string]any)
	deleted2, _ := obj2["deletedEntries"].([]any)
	if len(deleted2) != 1 || deleted2[0] != "lt-gone" {
		t.Errorf("deletedEntries lt = %v", obj2["deletedEntries"])
	}
	// Empty collections key present, ai absent when empty.
	coll, _ := obj2["collections"].(map[string]any)
	if coll == nil {
		t.Fatal("collections key required")
	}
	if _, present := coll["ai"]; present {
		t.Error("empty ai should be dropped")
	}
}

func TestEntrySortingOnResolve(t *testing.T) {
	deps := fixedDeps(6000)
	source := FreshState(deps)
	source.Entries = []Entry{
		testEntry("b", 10, 30, "b"),
		testEntry("a", 10, 20, "a"),
		testEntry("c", 40, 50, "c"),
	}
	packet, err := DecodeBackup(EncodeBackup(source, 1, []any{}))
	mustNoErr(t, err)
	next, err := ResolveImport(FreshState(deps), packet, ImportChoices{}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	// start desc, then end desc, then id asc.
	if ids := entryIDs(next.Entries); !idsEqual(ids, []string{"c", "b", "a"}) {
		t.Errorf("sorted ids = %v, want [c b a]", ids)
	}
}
