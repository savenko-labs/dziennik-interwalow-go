package journal

import (
	"errors"
	"fmt"
	"strconv"
)

// LegacyRecordObj mirrors legacyRecord(): the entry object minus
// revisionId/previousRevisionId/updatedAt.
func LegacyRecordObj(obj map[string]any) map[string]any {
	out := make(map[string]any, len(obj))
	for k, v := range obj {
		if k == "revisionId" || k == "previousRevisionId" || k == "updatedAt" {
			continue
		}
		out[k] = v
	}
	return out
}

func legacyHashHex(id string, start, end float64, note, tag string, blocked bool) string {
	data := jsStringifyValue([]any{id, start, end, note, tag, blocked})
	var a uint32 = 2166136261
	var b uint32 = 5381
	for _, unit := range utf16Units(data) {
		a = (a ^ uint32(unit)) * 16777619
		b = (b * 33) ^ uint32(unit)
	}
	return "legacy:" + id + ":" + strconv.FormatUint(uint64(a), 16) + "-" + strconv.FormatUint(uint64(b), 16)
}

// UpgradeEntry mirrors upgradeEntry(): entries without a revisionId get a
// deterministic legacy revision derived from their content.
func UpgradeEntry(e Entry) Entry {
	if e.RevisionID != "" {
		return e
	}
	out := e
	out.AI = CloneEntryAI(e.AI)
	out.Extra = deleteExtraKey(e.Extra, "revisionId", "previousRevisionId", "updatedAt")
	out.RevisionID = legacyHashHex(e.ID, e.Start, e.End, e.Note, e.Tag, e.Blocked)
	out.PreviousRevisionID = nil
	end := e.End
	out.UpdatedAt = &end
	return out
}

func upgradeEntryObj(e map[string]any) map[string]any {
	if rev, ok := strVal(e["revisionId"]); ok && rev != "" {
		return e
	}
	out := make(map[string]any, len(e)+3)
	for k, v := range e {
		out[k] = v
	}
	id, _ := strVal(e["id"])
	start, _ := numVal(e["start"])
	end, _ := numVal(e["end"])
	note, _ := strVal(e["note"])
	tag, _ := strVal(e["tag"])
	blocked, _ := boolVal(e["blocked"])
	out["revisionId"] = legacyHashHex(id, start, end, note, tag, blocked)
	out["previousRevisionId"] = nil
	out["updatedAt"] = end
	return out
}

// LegacyStateObj mirrors legacyState() on a generic object: identity and
// collection keys stripped, schemaVersion 3, entries reduced to legacy shape.
func LegacyStateObj(stateObj map[string]any) map[string]any {
	out := make(map[string]any, len(stateObj))
	for k, v := range stateObj {
		switch k {
		case "journalId", "revision", "manifest", "collections", "timeZone", "deletedEntries":
			continue
		}
		out[k] = v
	}
	out["schemaVersion"] = float64(3)
	if entries, ok := asSlice(out["entries"]); ok {
		mapped := make([]any, len(entries))
		for i, e := range entries {
			if m, ok := asMap(e); ok {
				mapped[i] = LegacyRecordObj(m)
			} else {
				mapped[i] = e
			}
		}
		out["entries"] = mapped
	}
	return out
}

// StateMetadata mirrors metadata() in js/migration.js.
type StateMetadata struct {
	JournalID   string
	Revision    string
	Manifest    []ManifestItem
	Collections Collections
	TimeZone    string
}

// Metadata returns fresh identity/collection metadata for a new journal.
func Metadata(deps Deps) StateMetadata {
	d := resolveDeps(deps)
	return StateMetadata{
		JournalID:   d.NewUUID(),
		Revision:    d.NewUUID(),
		Manifest:    []ManifestItem{},
		Collections: Collections{},
		TimeZone:    "Europe/Warsaw",
	}
}

// FreshState mirrors fresh() in js/migration.js.
func FreshState(deps Deps) State {
	md := Metadata(deps)
	return State{
		SchemaVersion: SchemaVersion,
		JournalID:     md.JournalID,
		Revision:      md.Revision,
		Manifest:      []ManifestItem{},
		Collections:   Collections{},
		TimeZone:      md.TimeZone,
		Session:       nil,
		Current:       nil,
		Editor:        nil,
		Wake:          false,
		Filter:        "today",
		LastBackupAt:  nil,
		Entries:       []Entry{},
	}
}

// --- validation on generic objects (js/migration.js validateBase etc.) ----

func validateBaseObj(s map[string]any) error {
	entries, entriesOk := asSlice(s["entries"])
	_, wakeIsBool := boolVal(s["wake"])
	filter, filterIsStr := strVal(s["filter"])
	if !entriesOk || !wakeIsBool || !filterIsStr || (filter != "today" && filter != "all") {
		return errors.New("Nieprawidłowa struktura stanu.")
	}
	// session
	sessionVal, sessionPresent := s["session"]
	if !(sessionPresent && sessionVal == nil) {
		session, isMap := asMap(sessionVal)
		if !isMap {
			return errors.New("Nieprawidłowy zakres pomiaru.")
		}
		start, startOk := numVal(session["start"])
		if !sessionPresent || !startOk || !ValidTime(start) {
			return errors.New("Nieprawidłowy zakres pomiaru.")
		}
		endVal, endPresent := session["end"]
		if !(endPresent && endVal == nil) {
			end, endOk := numVal(endVal)
			if !endPresent || !endOk || !ValidTime(end) || end < start {
				return errors.New("Nieprawidłowy zakres pomiaru.")
			}
		}
	}
	// current
	currentVal, currentPresent := s["current"]
	if !(currentPresent && currentVal == nil) {
		current, isMap := asMap(currentVal)
		session, sessionIsMap := asMap(sessionVal)
		cStart, cOk := numVal(anyCurrentStart(current))
		fail := !isMap || !cOk || !ValidTime(cStart) || !sessionIsMap
		if sessionIsMap {
			if endVal, endPresent := session["end"]; !endPresent || endVal != nil {
				fail = true
			}
			sStart, sOk := numVal(session["start"])
			if !sOk || cStart < sStart {
				fail = true
			}
		} else {
			fail = true
		}
		if fail {
			return errors.New("Nieprawidłowy bieżący interwał.")
		}
	}
	// active measurement needs a current
	if session, isMap := asMap(sessionVal); isMap {
		if endVal, ok := session["end"]; ok && endVal == nil {
			if currentPresent && currentVal == nil {
				return errors.New("Brak bieżącego interwału w aktywnym pomiarze.")
			}
		}
	}
	ids := map[string]bool{}
	for _, ev := range entries {
		e, isMap := asMap(ev)
		id, idOk := strVal(e["id"])
		start, startOk := numVal(e["start"])
		end, endOk := numVal(e["end"])
		_, noteOk := strVal(e["note"])
		_, blockedOk := boolVal(e["blocked"])
		if !isMap || !idOk || id == "" || ids[id] || !startOk || !endOk ||
			!ValidTime(start) || !ValidTime(end) || end < start || !noteOk || !blockedOk {
			return errors.New("Nieprawidłowy interwał lub powtórzony identyfikator.")
		}
		ids[id] = true
	}
	editorVal, editorPresent := s["editor"]
	if !(editorPresent && editorVal == nil) {
		editor, isStr := strVal(editorVal)
		if !editorPresent || !isStr || !ids[editor] {
			return errors.New("Nieprawidłowy edytowany wpis.")
		}
	}
	return nil
}

func anyCurrentStart(m map[string]any) any {
	if m == nil {
		return nil
	}
	return m["start"]
}

// ValidateBaseObj mirrors validateBase() from js/migration.js.
func ValidateBaseObj(s map[string]any) error {
	if s == nil {
		return errors.New("Nieprawidłowa struktura stanu.")
	}
	return validateBaseObj(s)
}

func validateVersionObj(s map[string]any, version int) error {
	if err := validateBaseObj(s); err != nil {
		return err
	}
	sv, svOk := numVal(s["schemaVersion"])
	lbVal, lbPresent := s["lastBackupAt"]
	lbOk := lbPresent && lbVal == nil
	if !lbOk {
		if lb, ok := numVal(lbVal); ok && lbPresent && ValidTime(lb) {
			lbOk = true
		}
	}
	tagOk := true
	if entries, ok := asSlice(s["entries"]); ok {
		for _, ev := range entries {
			e, _ := asMap(ev)
			if _, ok := strVal(e["tag"]); !ok {
				tagOk = false
				break
			}
		}
	}
	if !svOk || sv != float64(version) || !lbOk || !tagOk {
		return errors.New("Nieprawidłowa struktura wersjonowanych danych.")
	}
	return nil
}

// ValidateVersionObj mirrors validateVersion() from js/migration.js.
func ValidateVersionObj(s map[string]any, version int) error {
	if s == nil {
		return errors.New("Nieprawidłowa struktura stanu.")
	}
	return validateVersionObj(s, version)
}

func copyObj(in map[string]any) map[string]any {
	out := make(map[string]any, len(in))
	for k, v := range in {
		out[k] = v
	}
	return out
}

// MigrateObject transliterates migrateState() on a generic JSON object.
// The input is not mutated; numbers stay json.Number where untouched.
func MigrateObject(v any, deps Deps) (map[string]any, error) {
	d := resolveDeps(deps)
	root, isMap := asMap(v)
	if !isMap {
		// JS: version is undefined for non-objects -> unsupported version.
		root = map[string]any{}
	} else {
		// Deep copy so callers' objects are never mutated.
		b, err := marshalNoEscape(root)
		if err != nil {
			return nil, err
		}
		cp, err := decodeJSONObject(string(b))
		if err != nil {
			return nil, err
		}
		root = cp
	}

	versionVal, hasVersion := root["schemaVersion"]
	if !hasVersion || versionVal == nil {
		if alt, ok := root["version"]; ok && alt != nil {
			versionVal = alt
			hasVersion = true
		}
	}
	version, versionIsNum := numVal(versionVal)
	if !hasVersion || versionVal == nil {
		versionIsNum = false
	}
	if _, svPresent := root["schemaVersion"]; !svPresent || root["schemaVersion"] == nil {
		if versionIsNum && (version == 2 || version == 3) {
			root["schemaVersion"] = versionVal
		}
	}

	if versionIsNum && version == 1 {
		if err := validateBaseObj(root); err != nil {
			return nil, err
		}
		// migrateV1ToV2
		out := copyObj(root)
		out["schemaVersion"] = float64(2)
		entries, _ := asSlice(root["entries"])
		mapped := make([]any, len(entries))
		for i, ev := range entries {
			e, _ := asMap(ev)
			ne := copyObj(e)
			if tagVal, ok := ne["tag"]; !ok || tagVal == nil {
				ne["tag"] = ""
			}
			mapped[i] = ne
		}
		out["entries"] = mapped
		if lb, ok := out["lastBackupAt"]; !ok || lb == nil {
			out["lastBackupAt"] = nil
		}
		root = out
		version = 2
		versionIsNum = true
	}
	if versionIsNum && version == 2 {
		if err := validateVersionObj(root, 2); err != nil {
			return nil, err
		}
		out := copyObj(root)
		out["schemaVersion"] = float64(3)
		root = out
		version = 3
	}
	if versionIsNum && version == 3 {
		if err := validateVersionObj(root, 3); err != nil {
			return nil, err
		}
		legacy := copyObj(root)
		delete(legacy, "events")
		out := copyObj(legacy)
		out["journalId"] = d.NewUUID()
		out["revision"] = d.NewUUID()
		out["manifest"] = []any{}
		out["collections"] = map[string]any{}
		out["timeZone"] = "Europe/Warsaw"
		out["schemaVersion"] = float64(4)
		entries, _ := asSlice(legacy["entries"])
		mapped := make([]any, len(entries))
		for i, ev := range entries {
			e, _ := asMap(ev)
			mapped[i] = upgradeEntryObj(e)
		}
		out["entries"] = mapped
		return out, nil
	}
	if !versionIsNum || version != float64(SchemaVersion) {
		return nil, errors.New("Nieobsługiwana wersja danych. Nie zmieniono lokalnych danych.")
	}
	// v4
	if err := validateVersionObj(root, 4); err != nil {
		return nil, err
	}
	mainState := copyObj(root)
	delete(mainState, "events")
	journalID, jOk := strVal(root["journalId"])
	revision, rOk := strVal(root["revision"])
	_, tzPresent := root["timeZone"]
	timeZone, tzIsStr := strVal(root["timeZone"])
	if !jOk || journalID == "" || !rOk || revision == "" || !tzPresent || !tzIsStr {
		return nil, errors.New("Niepełny stan v4.")
	}
	if _, err := LoadZone(timeZone); err != nil {
		return nil, fmt.Errorf("Invalid time zone specified: %s", timeZone)
	}
	if err := validateManifestObj(root["manifest"]); err != nil {
		return nil, err
	}
	if collVal, ok := root["collections"]; ok && isTruthyJSON(collVal) {
		if err := validateCollectionsObj(collVal); err != nil {
			return nil, err
		}
	}
	if entries, ok := asSlice(root["entries"]); ok {
		for _, ev := range entries {
			e, _ := asMap(ev)
			rev, ok := strVal(e["revisionId"])
			if !ok || rev == "" {
				return nil, errors.New("Brak rewizji wpisu.")
			}
		}
	}
	return mainState, nil
}

// MigrateState migrates any parsed JSON value into a typed State.
func MigrateState(v any, deps Deps) (State, error) {
	obj, err := MigrateObject(v, deps)
	if err != nil {
		return State{}, err
	}
	return StateFromGeneric(obj)
}
