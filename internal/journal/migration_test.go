package journal

import (
	"os"
	"strings"
	"testing"
)

func TestBackupTestowyV2MigratesToV4(t *testing.T) {
	raw, err := os.ReadFile("../../backup-testowy.json")
	mustNoErr(t, err)
	backup, err := decodeJSONAny(string(raw))
	mustNoErr(t, err)
	backupMap, _ := backup.(map[string]any)
	migrated, err := MigrateObject(backupMap, fixedDeps(1234))
	mustNoErr(t, err)
	if migrated["schemaVersion"] == nil {
		t.Fatal("schemaVersion missing")
	}
	sv, _ := numVal(migrated["schemaVersion"])
	if sv != 4 {
		t.Errorf("schemaVersion = %v, want 4", sv)
	}
	wantEntries, _ := backupMap["entries"].([]any)
	gotEntries, _ := migrated["entries"].([]any)
	if len(gotEntries) != len(wantEntries) {
		t.Fatalf("entries %d, want %d", len(gotEntries), len(wantEntries))
	}
	for i := range wantEntries {
		wantID, _ := wantEntries[i].(map[string]any)["id"]
		gotID, _ := gotEntries[i].(map[string]any)["id"]
		if wantID != gotID {
			t.Errorf("entry %d id %v != %v", i, gotID, wantID)
		}
		rev, _ := strVal(gotEntries[i].(map[string]any)["revisionId"])
		if rev == "" {
			t.Errorf("entry %d missing revisionId after upgrade", i)
		}
	}
	if _, hasEvents := migrated["events"]; hasEvents {
		t.Error("events key should be stripped")
	}
}

func TestFreshStateShape(t *testing.T) {
	st := FreshState(fixedDeps(42))
	if st.SchemaVersion != 4 || st.Filter != "today" || st.TimeZone != "Europe/Warsaw" {
		t.Errorf("bad fresh metadata: %+v", st)
	}
	if st.JournalID == "" || st.Revision == "" {
		t.Error("fresh ids required")
	}
	if st.Session != nil || st.Current != nil || st.Editor != nil || st.LastBackupAt != nil {
		t.Error("fresh nullable fields must be nil")
	}
	if st.Entries == nil || st.Manifest == nil {
		t.Error("fresh slices must be non-nil")
	}
	generic := GenericFromState(st)
	entries, ok := generic["entries"].([]any)
	if !ok || len(entries) != 0 {
		t.Errorf("entries should marshal as [], got %v", generic["entries"])
	}
	manifest, ok := generic["manifest"].([]any)
	if !ok || len(manifest) != 0 {
		t.Errorf("manifest should marshal as [], got %v", generic["manifest"])
	}
}

func v1Fixture() map[string]any {
	return map[string]any{
		"schemaVersion": jsonNumber(1),
		"session":       nil,
		"current":       nil,
		"editor":        nil,
		"wake":          false,
		"filter":        "today",
		"entries": []any{
			map[string]any{
				"id": "e1", "start": jsonNumber(10), "end": jsonNumber(20),
				"note": "pierwszy", "blocked": false,
			},
		},
	}
}

func jsonNumber(n int) (out any) {
	// helper via decode to keep json.Number type without importing here twice
	v, _ := decodeJSONAny(strings.TrimSpace(strings.Repeat(" ", 0) + "0"))
	_ = v
	// Use package-level conversion through canonical decode:
	parsed, _ := decodeJSONAny(intString(n))
	return parsed
}

func intString(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	if neg {
		return "-" + s
	}
	return s
}

func TestMigrateV1AddsTagAndLegacyRevision(t *testing.T) {
	migrated, err := MigrateObject(v1Fixture(), fixedDeps(7))
	mustNoErr(t, err)
	sv, _ := numVal(migrated["schemaVersion"])
	if sv != 4 {
		t.Fatalf("schema = %v", sv)
	}
	entries, _ := migrated["entries"].([]any)
	entry, _ := entries[0].(map[string]any)
	if entry["tag"] != "" {
		t.Errorf("tag = %v, want empty", entry["tag"])
	}
	rev, _ := strVal(entry["revisionId"])
	if !strings.HasPrefix(rev, "legacy:e1:") {
		t.Errorf("revisionId = %q", rev)
	}
	if entry["previousRevisionId"] != nil {
		t.Errorf("previousRevisionId should be null, got %v", entry["previousRevisionId"])
	}
	if _, present := migrated["lastBackupAt"]; !present {
		t.Error("lastBackupAt should be present (null) after v1->v2")
	}
}

func TestMigrateV3StripsEventsAndUpgrades(t *testing.T) {
	obj := v1Fixture()
	obj["schemaVersion"] = jsonNumber(3)
	obj["lastBackupAt"] = nil
	obj["events"] = []any{map[string]any{"id": "x"}}
	entries, _ := obj["entries"].([]any)
	first := entries[0].(map[string]any)
	first["tag"] = "gra"
	migrated, err := MigrateObject(obj, fixedDeps(9))
	mustNoErr(t, err)
	if _, has := migrated["events"]; has {
		t.Error("events should be stripped in v3->v4")
	}
	sv, _ := numVal(migrated["schemaVersion"])
	if sv != 4 {
		t.Errorf("schema = %v", sv)
	}
}

func TestMigrateRejectsBadZoneAndUnsupported(t *testing.T) {
	st := FreshState(fixedDeps(1))
	obj := GenericFromState(st)
	obj["timeZone"] = "Nope/Nowhere"
	if _, err := MigrateObject(obj, fixedDeps(1)); err == nil {
		t.Error("bad zone should error")
	}
	obj2 := GenericFromState(st)
	obj2["schemaVersion"] = jsonNumber(8)
	_, err := MigrateObject(obj2, fixedDeps(1))
	mustErrContains(t, err, "Nieobsługiwana wersja")
}

func TestValidateBaseMessages(t *testing.T) {
	base := func() map[string]any {
		st := FreshState(fixedDeps(3))
		st.Entries = []Entry{testEntry("a", 10, 20, "x")}
		return GenericFromState(st)
	}

	// Duplicate id.
	dup := base()
	entries, _ := dup["entries"].([]any)
	dup["entries"] = append(entries, entries[0])
	mustErrContains(t, ValidateBaseObj(dup), "Nieprawidłowy interwał lub powtórzony identyfikator.")

	// Bad editor.
	badEd := base()
	badEd["editor"] = "missing"
	mustErrContains(t, ValidateBaseObj(badEd), "Nieprawidłowy edytowany wpis.")

	// Session open without current.
	open := base()
	open["session"] = map[string]any{"start": jsonNumber(1), "end": nil}
	open["current"] = nil
	mustErrContains(t, ValidateBaseObj(open), "Brak bieżącego interwału w aktywnym pomiarze.")

	// Current without session.
	noSess := base()
	noSess["session"] = nil
	noSess["current"] = map[string]any{"start": jsonNumber(5)}
	mustErrContains(t, ValidateBaseObj(noSess), "Nieprawidłowy bieżący interwał.")

	// Structure.
	broken := base()
	broken["wake"] = "yes"
	mustErrContains(t, ValidateBaseObj(broken), "Nieprawidłowa struktura stanu.")
}

func TestUpgradeEntryDeterministicAndBlocked(t *testing.T) {
	legacy := Entry{ID: "stary", Start: 10, End: 20, Note: "Stary wpis", Tag: "", Blocked: true}
	up1 := UpgradeEntry(legacy)
	up2 := UpgradeEntry(legacy)
	if up1.RevisionID == "" || up1.RevisionID != up2.RevisionID {
		t.Errorf("revision ids differ: %q %q", up1.RevisionID, up2.RevisionID)
	}
	if !up1.Blocked {
		t.Error("blocked must survive upgrade")
	}
	if up1.UpdatedAt == nil || *up1.UpdatedAt != 20 {
		t.Error("updatedAt should be end")
	}
	generic := GenericFromEntry(up1)
	if val, present := generic["previousRevisionId"]; !present || val != nil {
		t.Errorf("previousRevisionId should be present null, got %v present=%v", val, present)
	}
	// Already-upgraded entries are returned unchanged.
	again := UpgradeEntry(up1)
	if again.RevisionID != up1.RevisionID {
		t.Error("upgrade of upgraded entry must be identity")
	}
}

func TestLegacyStateRoundTripShape(t *testing.T) {
	st := FreshState(fixedDeps(5))
	st.Entries = []Entry{testEntry("a", 10, 20, "x")}
	legacy := LegacyStateObj(GenericFromState(st))
	sv, _ := numVal(legacy["schemaVersion"])
	if sv != 3 {
		t.Errorf("legacy schema = %v", sv)
	}
	for _, stripped := range []string{"journalId", "revision", "manifest", "collections", "timeZone", "deletedEntries"} {
		if _, present := legacy[stripped]; present {
			t.Errorf("%s should be stripped", stripped)
		}
	}
	entries, _ := legacy["entries"].([]any)
	entry, _ := entries[0].(map[string]any)
	if _, present := entry["revisionId"]; present {
		t.Error("legacy entries must not carry revisionId")
	}
}

func TestValidateVersionTagRequirement(t *testing.T) {
	st := FreshState(fixedDeps(2))
	obj := GenericFromState(st)
	obj["schemaVersion"] = jsonNumber(3)
	obj["entries"] = []any{
		map[string]any{"id": "a", "start": jsonNumber(1), "end": jsonNumber(2), "note": "n", "blocked": false},
	}
	mustErrContains(t, ValidateVersionObj(obj, 3), "Nieprawidłowa struktura wersjonowanych danych.")
	obj["entries"].([]any)[0].(map[string]any)["tag"] = ""
	if err := ValidateVersionObj(obj, 3); err != nil {
		t.Errorf("valid v3 should pass: %v", err)
	}
}
