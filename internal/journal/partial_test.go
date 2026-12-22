package journal

import (
	"strings"
	"testing"
)

func partialBaseState() State {
	deps := fixedDeps(7000)
	mk := func(id, s, e, note string) Entry {
		entry := testEntry(id, parseMS(s), parseMS(e), note)
		entry.RevisionID = "r-" + id
		return entry
	}
	st := FreshState(deps)
	st.Entries = []Entry{
		mk("gra", "2026-12-04T19:00:00+01:00", "2026-12-04T22:30:00+01:00", "Gra"),
		mk("rutyna", "2026-12-04T22:30:00+01:00", "2026-12-04T23:10:00+01:00", "Rutyna"),
		mk("sen", "2026-12-04T23:10:00+01:00", "2026-12-05T07:40:00+01:00", "Sen"),
		mk("rano", "2026-12-05T07:40:00+01:00", "2026-12-05T08:30:00+01:00", "Rano"),
	}
	st.Session = &Session{Start: parseMS("2026-12-04T19:00:00+01:00")}
	st.Current = &Running{Start: parseMS("2026-12-05T08:30:00+01:00")}
	st.Editor = strPtrCopy("sen")
	lastBackup := parseMS("2026-12-01T10:00:00+01:00")
	st.LastBackupAt = &lastBackup
	copied := parseMS("2026-12-05T07:00:00+01:00")
	st.LocalTransfer = &LocalTransfer{
		Deleted:          []string{"usuniety"},
		AnalysisCopiedAt: &copied,
	}
	st.Collections = Collections{
		Clusters: []Cluster{
			{ID: "c-sen", Name: "Sen", Color: "#366bcd", RevisionID: "cs1"},
			{ID: "c-gra", Name: "Gra", Color: "#112233", RevisionID: "cg1"},
		},
		Classifications: []Assignment{
			{ID: "sen", Kind: "single", ClusterIDs: []string{"c-sen"}, EntryRevision: "r-sen", Origin: "ai", RevisionID: "a-sen"},
			{ID: "gra", Kind: "single", ClusterIDs: []string{"c-gra"}, EntryRevision: "r-gra", Origin: "ai", RevisionID: "a-gra"},
		},
		AI: []Batch{
			{ID: "batch1", RevisionID: "ai1", Status: "reviewed", Decided: []string{}, Sources: []BatchSource{}},
		},
	}
	st.Manifest = []ManifestItem{
		{Name: "clusters", Version: 1, Key: "dziennik-interwalow-data:clusters:klucz-c"},
		{Name: "classifications", Version: 1, Key: "dziennik-interwalow-data:classifications:klucz-a"},
		{Name: "ai", Version: 1, Key: "dziennik-interwalow-data:ai:klucz-ai"},
	}
	return st
}

var partialNow = parseMS("2026-12-05T09:00:00+01:00")

func parseBackupObj(t *testing.T, text string) map[string]any {
	t.Helper()
	v, err := decodeJSONAny(text)
	mustNoErr(t, err)
	obj, _ := v.(map[string]any)
	if obj == nil {
		t.Fatal("backup is not an object")
	}
	return obj
}

func genericEntryIDs(obj map[string]any) []string {
	entries, _ := obj["entries"].([]any)
	ids := []string{}
	for _, eRaw := range entries {
		e, _ := eRaw.(map[string]any)
		id, _ := strVal(e["id"])
		ids = append(ids, id)
	}
	return ids
}

func TestPartialDayWindowWholeEntries(t *testing.T) {
	base := partialBaseState()
	text, ok := EncodePartialBackup(base, "day", partialNow, []any{}, fixedDeps(11))
	if !ok {
		t.Fatal("expected partial file")
	}
	file := parseBackupObj(t, text)
	if ids := genericEntryIDs(file); !idsEqual(ids, []string{"rutyna", "sen", "rano"}) {
		t.Fatalf("ids = %v", ids)
	}
	entries, _ := file["entries"].([]any)
	for _, eRaw := range entries {
		e, _ := eRaw.(map[string]any)
		if e["id"] == "sen" {
			start, _ := numVal(e["start"])
			end, _ := numVal(e["end"])
			if start != parseMS("2026-12-04T23:10:00+01:00") || end != parseMS("2026-12-05T07:40:00+01:00") {
				t.Errorf("sen window trimmed: %v..%v", start, end)
			}
		}
	}
}

func TestPartialSinceRules(t *testing.T) {
	base := partialBaseState()
	text, _ := EncodePartialBackup(base, "since", partialNow, []any{}, fixedDeps(12))
	if ids := genericEntryIDs(parseBackupObj(t, text)); !idsEqual(ids, []string{"sen", "rano"}) {
		t.Fatalf("since ids = %v", ids)
	}
	edited := base
	edited.Entries = append([]Entry{}, base.Entries...)
	for i := range edited.Entries {
		if edited.Entries[i].ID == "gra" {
			upd := parseMS("2026-12-05T08:00:00+01:00")
			edited.Entries[i].UpdatedAt = &upd
		}
	}
	text2, _ := EncodePartialBackup(edited, "since", partialNow, []any{}, fixedDeps(13))
	if ids := genericEntryIDs(parseBackupObj(t, text2)); !idsEqual(ids, []string{"gra", "sen", "rano"}) {
		t.Fatalf("edited since ids = %v", ids)
	}
	noMarker := base
	noMarker.LocalTransfer = &LocalTransfer{Deleted: []string{}}
	text3, _ := EncodePartialBackup(noMarker, "since", partialNow, []any{}, fixedDeps(14))
	if ids := genericEntryIDs(parseBackupObj(t, text3)); !idsEqual(ids, entryIDs(base.Entries)) {
		t.Fatalf("no-marker since ids = %v", ids)
	}
}

func TestPartialFieldExactness(t *testing.T) {
	base := partialBaseState()
	text, ok := EncodePartialBackup(base, "day", partialNow, []any{}, fixedDeps(15))
	if !ok {
		t.Fatal("expected file")
	}
	file := parseBackupObj(t, text)
	if file["editor"] != nil {
		t.Errorf("editor = %v, want null", file["editor"])
	}
	if deleted, _ := file["deletedEntries"].([]any); len(deleted) != 0 {
		t.Errorf("deletedEntries = %v", file["deletedEntries"])
	}
	coll, _ := file["collections"].(map[string]any)
	if _, present := coll["ai"]; present {
		t.Error("collections.ai must be absent in partial")
	}
	clusters, _ := coll["clusters"].([]any)
	clusterIDs := []string{}
	for _, cRaw := range clusters {
		c, _ := cRaw.(map[string]any)
		id, _ := strVal(c["id"])
		clusterIDs = append(clusterIDs, id)
	}
	if !idsEqual(clusterIDs, []string{"c-sen", "c-gra"}) {
		t.Errorf("clusters = %v", clusterIDs)
	}
	classifications, _ := coll["classifications"].([]any)
	if len(classifications) != 1 {
		t.Errorf("classifications = %v", classifications)
	}
	manifest, _ := file["manifest"].([]any)
	if len(manifest) != 2 {
		t.Fatalf("manifest = %v", manifest)
	}
	wantKeys := []string{
		"dziennik-interwalow-data:clusters:klucz-c",
		"dziennik-interwalow-data:classifications:klucz-a",
	}
	for i, mRaw := range manifest {
		m, _ := mRaw.(map[string]any)
		if m["key"] != wantKeys[i] {
			t.Errorf("manifest[%d].key = %v", i, m["key"])
		}
	}
	lastBackup, _ := numVal(file["lastBackupAt"])
	if lastBackup != *base.LastBackupAt {
		t.Error("lastBackupAt must be unchanged")
	}
	if file["partial"] != true || file["exportRange"] != "day" {
		t.Error("partial fields wrong")
	}
	if exportedAt, _ := numVal(file["exportedAt"]); exportedAt != partialNow {
		t.Error("exportedAt wrong")
	}
	if sv, _ := numVal(file["schemaVersion"]); sv != 4 {
		t.Error("schemaVersion must be 4")
	}
	if file["journalId"] != base.JournalID {
		t.Error("journalId must be preserved")
	}
}

func TestPartialManifestFallbackKey(t *testing.T) {
	base := partialBaseState()
	base.Manifest = []ManifestItem{}
	text, ok := EncodePartialBackup(base, "day", partialNow, []any{}, fixedDeps(16))
	if !ok {
		t.Fatal("expected file")
	}
	file := parseBackupObj(t, text)
	manifest, _ := file["manifest"].([]any)
	found := false
	for _, mRaw := range manifest {
		m, _ := mRaw.(map[string]any)
		if m["name"] == "clusters" {
			found = true
			key, _ := strVal(m["key"])
			if !strings.HasPrefix(key, "dziennik-interwalow-data:clusters:") || len(key) == len("dziennik-interwalow-data:clusters:") {
				t.Errorf("fallback key = %q", key)
			}
		}
	}
	if !found {
		t.Fatal("clusters manifest entry missing")
	}
	packet, err := DecodeBackup(text)
	mustNoErr(t, err)
	if len(packet.Incoming.Entries) != 3 {
		t.Errorf("decoded entries = %d, want 3", len(packet.Incoming.Entries))
	}
}

func TestPartialClassificationDroppedWhenClusterMissing(t *testing.T) {
	base := partialBaseState()
	base.Collections.Classifications = []Assignment{
		{ID: "sen", Kind: "single", ClusterIDs: []string{"c-brakujacy"}, EntryRevision: "r-sen", Origin: "ai", RevisionID: "a-sen"},
		{ID: "rano", Kind: "unknown", ClusterIDs: []string{}, EntryRevision: "r-rano", Origin: "ai", RevisionID: "a-rano"},
	}
	text, ok := EncodePartialBackup(base, "day", partialNow, []any{}, fixedDeps(17))
	if !ok {
		t.Fatal("expected file")
	}
	file := parseBackupObj(t, text)
	coll, _ := file["collections"].(map[string]any)
	classifications, _ := coll["classifications"].([]any)
	if len(classifications) != 1 {
		t.Fatalf("classifications = %v", classifications)
	}
	first, _ := classifications[0].(map[string]any)
	if first["id"] != "rano" {
		t.Errorf("kept classification = %v", first["id"])
	}
	packet, err := DecodeBackup(text)
	mustNoErr(t, err)
	if len(packet.Incoming.Entries) != 3 {
		t.Errorf("decoded entries = %d", len(packet.Incoming.Entries))
	}
}

func TestPartialEmptySelectionAndCurrentOnly(t *testing.T) {
	deps := fixedDeps(18)
	empty := FreshState(deps)
	if _, ok := EncodePartialBackup(empty, "day", partialNow, []any{}, deps); ok {
		t.Error("empty selection must return false")
	}
	only := FreshState(deps)
	only.Session = &Session{Start: partialNow - 60000}
	only.Current = &Running{Start: partialNow - 60000}
	text, ok := EncodePartialBackup(only, "since", partialNow, []any{}, deps)
	if !ok {
		t.Fatal("current-only must produce a file")
	}
	file := parseBackupObj(t, text)
	if entries, _ := file["entries"].([]any); len(entries) != 0 {
		t.Errorf("entries = %v", file["entries"])
	}
	current, _ := file["current"].(map[string]any)
	if current == nil {
		t.Fatal("current missing")
	}
	if start, _ := numVal(current["start"]); start != partialNow-60000 {
		t.Errorf("current.start = %v", start)
	}
}

func TestPartialLogsOnOff(t *testing.T) {
	base := partialBaseState()
	event := map[string]any{
		"id": strings.Repeat("1", 32), "type": "action", "kind": "edit",
		"at": partialNow, "offset": float64(60),
	}
	withLogs, _ := EncodePartialBackup(base, "day", partialNow, []any{event}, fixedDeps(19))
	file := parseBackupObj(t, withLogs)
	events, _ := file["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("events = %v", events)
	}
	without, _ := EncodePartialBackup(base, "day", partialNow, []any{}, fixedDeps(20))
	if evs, _ := parseBackupObj(t, without)["events"].([]any); len(evs) != 0 {
		t.Errorf("events without logs = %v", evs)
	}
}

func TestPartialRoundTripNoPartialFieldsLocally(t *testing.T) {
	base := partialBaseState()
	text, _ := EncodePartialBackup(base, "day", partialNow, []any{}, fixedDeps(21))
	packet, err := DecodeBackup(text)
	mustNoErr(t, err)
	if !packet.Incoming.Partial {
		t.Error("incoming should be partial")
	}
	next, err := ResolveImport(FreshState(fixedDeps(22)), packet, ImportChoices{}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	ids := entryIDs(next.Entries)
	// order-insensitive compare
	sorted := append([]string{}, ids...)
	for i := 0; i < len(sorted); i++ {
		for j := i + 1; j < len(sorted); j++ {
			if sorted[j] < sorted[i] {
				sorted[i], sorted[j] = sorted[j], sorted[i]
			}
		}
	}
	if !idsEqual(sorted, []string{"rano", "rutyna", "sen"}) {
		t.Errorf("ids = %v", sorted)
	}
	if next.Partial || next.ExportedAt != nil || next.ExportRange != "" {
		t.Error("partial fields leaked into local state")
	}
	// Merge onto a journal without a running measurement adopts the pair
	// carried by the partial packet.
	if next.Current == nil || next.Current.Start != base.Current.Start {
		t.Error("merge should adopt source current")
	}
}

func TestPartialImportKeepsOutsideEntries(t *testing.T) {
	base := partialBaseState()
	text, _ := EncodePartialBackup(base, "day", partialNow, []any{}, fixedDeps(23))
	packet, err := DecodeBackup(text)
	mustNoErr(t, err)
	local := FreshState(fixedDeps(24))
	localEntry := testEntry("gra", parseMS("2026-12-04T19:00:00+01:00"), parseMS("2026-12-04T22:30:00+01:00"), "Gra lokalnie")
	local.Entries = []Entry{localEntry}
	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	if len(next.Entries) != 4 {
		t.Fatalf("entries = %d, want 4 (%v)", len(next.Entries), entryIDs(next.Entries))
	}
}

func TestPartialDesktopSnapshotUsesExportedAt(t *testing.T) {
	base := partialBaseState()
	text, _ := EncodePartialBackup(base, "day", partialNow, []any{}, fixedDeps(25))
	packet, err := DecodeBackup(text)
	mustNoErr(t, err)
	next, err := ResolveImport(FreshState(fixedDeps(26)), packet, ImportChoices{}, ImportMergeDesktop, 1, Deps{})
	mustNoErr(t, err)
	if next.LocalTransfer == nil || next.LocalTransfer.Snapshot == nil {
		t.Fatal("snapshot missing")
	}
	if next.LocalTransfer.Snapshot.At == nil || *next.LocalTransfer.Snapshot.At != partialNow {
		t.Errorf("snapshot.at = %v, want %v", next.LocalTransfer.Snapshot.At, partialNow)
	}
	if next.LocalTransfer.Snapshot.Current == nil || next.LocalTransfer.Snapshot.Current.Start != base.Current.Start {
		t.Error("snapshot.current should mirror source current")
	}
}

func TestPartialKeepsLocalSessionWithoutRecover(t *testing.T) {
	base := partialBaseState()
	text, _ := EncodePartialBackup(base, "day", partialNow, []any{}, fixedDeps(27))
	packet, err := DecodeBackup(text)
	mustNoErr(t, err)
	local := FreshState(fixedDeps(28))
	local.Session = &Session{Start: 1000}
	local.Current = &Running{Start: 2000}
	next, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	if next.Session == nil || next.Session.Start != 1000 {
		t.Error("local session must be preserved")
	}
	if next.Current == nil || next.Current.Start != 2000 {
		t.Error("local current must be preserved")
	}
}

func TestDecodeRejectsInvalidPartialFields(t *testing.T) {
	base := partialBaseState()
	text, _ := EncodePartialBackup(base, "day", partialNow, []any{}, fixedDeps(29))
	good := parseBackupObj(t, text)
	patches := []map[string]any{
		{"partial": false},
		{"exportRange": "all"},
		{"exportedAt": jsonNumber(0)},
		{"exportedAt": jsonNumber(9000000000000000)},
		{"exportedAt": "jutro"},
		{"schemaVersion": jsonNumber(3)},
		{"format": "cluster-decisions/v1"},
	}
	for i, patch := range patches {
		obj := copyObj(good)
		for k, v := range patch {
			obj[k] = v
		}
		_, err := DecodeBackup(marshalStringNoEscape(obj))
		mustErrContains(t, err, "częściowej")
		_ = i
	}
	noExported := copyObj(good)
	delete(noExported, "exportedAt")
	_, err := DecodeBackup(marshalStringNoEscape(noExported))
	mustErrContains(t, err, "częściowej")
	if _, err := DecodeBackup(text); err != nil {
		t.Errorf("good partial should decode: %v", err)
	}
}

func partialPacket(entries []Entry, deleted []string) BackupPacket {
	src := FreshState(fixedDeps(30))
	src.Entries = entries
	src.LastBackupAt = float64Ptr(111)
	obj := GenericFromState(src)
	obj["deletedEntries"] = stringsToAny(deleted)
	obj["partial"] = true
	obj["exportRange"] = "day"
	obj["exportedAt"] = jsonNumber(222)
	obj["collections"] = map[string]any{}
	obj["manifest"] = []any{}
	obj["events"] = []any{}
	packet, err := DecodeBackup(marshalStringNoEscape(obj))
	if err != nil {
		panic(err)
	}
	return packet
}

func TestTombstonePoisoningScenarios(t *testing.T) {
	entryA := testEntry("A", parseMS("2026-12-04T10:00:00+01:00"), parseMS("2026-12-04T11:00:00+01:00"), "Wpis A")
	entryB := testEntry("B", parseMS("2026-12-04T11:00:00+01:00"), parseMS("2026-12-04T12:00:00+01:00"), "Wpis B")

	// (a) Empty recipient does not adopt a tombstone from a partial file.
	packetA := partialPacket([]Entry{entryB}, []string{"A"})
	restored, err := ResolveImport(FreshState(fixedDeps(31)), packetA, ImportChoices{}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	if ids := entryIDs(restored.Entries); !idsEqual(ids, []string{"B"}) {
		t.Fatalf("(a) entries = %v", ids)
	}
	if restored.LocalTransfer != nil {
		for _, d := range restored.LocalTransfer.Deleted {
			if d == "A" {
				t.Error("(a) tombstone A leaked")
			}
		}
	}
	olderSrc := FreshState(fixedDeps(32))
	olderSrc.Entries = []Entry{entryA, entryB}
	olderPacket, err := DecodeBackup(EncodeBackup(olderSrc, 333, []any{}))
	mustNoErr(t, err)
	nextA, err := ResolveImport(restored, olderPacket, ImportChoices{}, ImportMerge, 2, Deps{})
	mustNoErr(t, err)
	if len(nextA.Entries) != 2 {
		t.Errorf("(a) after older full import entries = %v", entryIDs(nextA.Entries))
	}

	// (b) Partial with a tombstone of a local entry does not remove it.
	localB := FreshState(fixedDeps(33))
	localB.Entries = []Entry{entryA}
	nextB, err := ResolveImport(localB, packetA, ImportChoices{}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	if len(nextB.Entries) != 2 {
		t.Errorf("(b) entries = %v", entryIDs(nextB.Entries))
	}
	if nextB.LocalTransfer != nil {
		for _, d := range nextB.LocalTransfer.Deleted {
			if d == "A" {
				t.Error("(b) tombstone A leaked")
			}
		}
	}

	// (c) A full backup still merges tombstones.
	srcC := FreshState(fixedDeps(34))
	srcC.Entries = []Entry{entryB}
	srcC.LocalTransfer = &LocalTransfer{Deleted: []string{"A"}}
	packetC, err := DecodeBackup(EncodeBackup(srcC, 444, []any{}))
	mustNoErr(t, err)
	nextC, err := ResolveImport(FreshState(fixedDeps(35)), packetC, ImportChoices{}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	if ids := entryIDs(nextC.Entries); !idsEqual(ids, []string{"B"}) {
		t.Errorf("(c) entries = %v", ids)
	}
	if nextC.LocalTransfer == nil || len(nextC.LocalTransfer.Deleted) != 1 || nextC.LocalTransfer.Deleted[0] != "A" {
		t.Errorf("(c) deleted = %+v", nextC.LocalTransfer)
	}
}
