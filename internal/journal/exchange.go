package journal

import (
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"time"
)

// EncodeBackup mirrors encodeBackup() from js/exchange.js: strips
// localTransfer, keeps only non-empty collections, upgrades entries.
func EncodeBackup(state State, at float64, events []any) string {
	obj := GenericFromState(state)
	delete(obj, "localTransfer")

	collections := map[string]any{}
	if len(state.Collections.Clusters) > 0 {
		rows, _ := collGenericRows(state.Collections, "clusters")
		collections["clusters"] = rows
	}
	if len(state.Collections.Classifications) > 0 {
		rows, _ := collGenericRows(state.Collections, "classifications")
		collections["classifications"] = rows
	}
	if len(state.Collections.AI) > 0 {
		rows, _ := collGenericRows(state.Collections, "ai")
		collections["ai"] = rows
	}
	obj["collections"] = collections

	var deleted []any
	if state.LocalTransfer != nil && state.LocalTransfer.Deleted != nil {
		deleted = stringsToAny(state.LocalTransfer.Deleted)
	} else if state.DeletedEntries != nil {
		deleted = stringsToAny(state.DeletedEntries)
	} else {
		deleted = []any{}
	}
	obj["deletedEntries"] = deleted

	entries := make([]any, 0, len(state.Entries))
	for _, e := range state.Entries {
		entries = append(entries, GenericFromEntry(UpgradeEntry(e)))
	}
	obj["entries"] = entries
	obj["lastBackupAt"] = at
	if events == nil {
		events = []any{}
	}
	obj["events"] = events
	return marshalPrettyNoEscape(obj)
}

func stringsToAny(list []string) []any {
	out := make([]any, len(list))
	for i, s := range list {
		out[i] = s
	}
	return out
}

// EncodePartialBackup mirrors encodePartialBackup(). It returns
// ("", false) when JS returns null (empty selection and no current).
func EncodePartialBackup(state State, rangeStr string, at float64, events []any, deps Deps) (string, bool) {
	d := resolveDeps(deps)
	var since *float64
	if state.LocalTransfer != nil && state.LocalTransfer.AnalysisCopiedAt != nil {
		v := *state.LocalTransfer.AnalysisCopiedAt
		since = &v
	}
	loc, err := LoadZone(state.TimeZone)
	if err != nil {
		loc = time.UTC
	}
	selected := SelectEntries(state, rangeStr, at, since, loc)
	// JS: if (!selected.length && !state.current) return null. The state
	// object passed in JS may lack `current` entirely; typed nil covers it.
	if len(selected) == 0 && state.Current == nil {
		return "", false
	}
	ids := map[string]bool{}
	for _, e := range selected {
		ids[e.ID] = true
	}
	collections := map[string]any{}
	clusterIDSet := map[string]bool{}
	if len(state.Collections.Clusters) > 0 {
		rows, _ := collGenericRows(state.Collections, "clusters")
		collections["clusters"] = rows
		for _, c := range state.Collections.Clusters {
			clusterIDSet[c.ID] = true
		}
	}
	classifications := []Assignment{}
	for _, row := range state.Collections.Classifications {
		if !ids[row.ID] {
			continue
		}
		allKnown := true
		for _, cid := range row.ClusterIDs {
			if !clusterIDSet[cid] {
				allKnown = false
				break
			}
		}
		if allKnown {
			classifications = append(classifications, row)
		}
	}
	if len(classifications) > 0 {
		coll := Collections{Classifications: classifications}
		rows, _ := collGenericRows(coll, "classifications")
		collections["classifications"] = rows
	}

	manifest := []any{}
	for _, name := range CollectionNames {
		rowsRaw, present := collections[name]
		rows, _ := asSlice(rowsRaw)
		if !present || len(rows) == 0 {
			continue
		}
		key := ""
		for _, item := range state.Manifest {
			if item.Name == name {
				key = item.Key
				break
			}
		}
		if key == "" {
			key = DataPrefix + name + ":" + d.NewUUID()
		}
		manifest = append(manifest, map[string]any{
			"name": name, "version": float64(1), "key": key,
		})
	}

	entries := make([]any, 0, len(selected))
	for _, e := range selected {
		entries = append(entries, GenericFromEntry(UpgradeEntry(e)))
	}
	var sessionAny any
	if state.Session != nil {
		sessionAny = GenericFromState(State{Session: state.Session})["session"]
	}
	var currentAny any
	if state.Current != nil {
		currentAny = map[string]any{"start": state.Current.Start}
	}
	var lastBackupAny any
	if state.LastBackupAt != nil {
		lastBackupAny = *state.LastBackupAt
	}
	if events == nil {
		events = []any{}
	}
	obj := map[string]any{
		"schemaVersion":  float64(state.SchemaVersion),
		"journalId":      state.JournalID,
		"revision":       state.Revision,
		"timeZone":       state.TimeZone,
		"wake":           state.Wake,
		"filter":         state.Filter,
		"session":        sessionAny,
		"current":        currentAny,
		"editor":         nil,
		"entries":        entries,
		"collections":    collections,
		"manifest":       manifest,
		"deletedEntries": []any{},
		"lastBackupAt":   lastBackupAny,
		"partial":        true,
		"exportRange":    rangeStr,
		"exportedAt":     at,
		"events":         events,
	}
	return marshalPrettyNoEscape(obj), true
}

// EncodeDecisions mirrors encodeDecisions(): a cluster-decisions/v1 packet
// with entries empty and exported batches filtered out.
func EncodeDecisions(state State, at float64) string {
	clusters := state.Collections.Clusters
	classifications := state.Collections.Classifications
	ai := []Batch{}
	for _, b := range state.Collections.AI {
		if b.Status != "exported" {
			ai = append(ai, b)
		}
	}
	coll := Collections{Clusters: clusters, Classifications: classifications, AI: ai}
	manifest := []ManifestItem{}
	for _, item := range state.Manifest {
		length, _ := collectionSlice(coll, item.Name)
		if length > 0 {
			manifest = append(manifest, item)
		}
	}
	temp := State{
		Format:        "cluster-decisions/v1",
		SchemaVersion: 4,
		JournalID:     state.JournalID,
		Revision:      state.Revision,
		TimeZone:      state.TimeZone,
		Current:       nil,
		Session:       nil,
		Editor:        nil,
		Entries:       []Entry{},
		Wake:          false,
		Filter:        "all",
		Manifest:      manifest,
		Collections:   coll,
	}
	return EncodeBackup(temp, at, []any{})
}

// BackupPacket is the decoded form of a backup file (decodeBackup result).
type BackupPacket struct {
	Incoming      State
	IncomingObj   map[string]any
	Events        []any
	Digest        string
	DecisionsOnly bool
	Legacy        bool
}

func schemaVersionIs(obj map[string]any, version float64) bool {
	v, ok := numVal(obj["schemaVersion"])
	return ok && v == version
}

func isNullKey(obj map[string]any, key string) bool {
	v, present := obj[key]
	return present && v == nil
}

func truncatedJSONError(text string, err error) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return false
	}
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var synErr *json.SyntaxError
	if errors.As(err, &synErr) {
		// Genuine end-of-input failures only: an invalid character at the
		// final position (e.g. "\u0Z") is a syntax error, matching the JS
		// position === text.length check semantics test-for-test.
		return strings.Contains(synErr.Error(), "unexpected end of JSON input")
	}
	return false
}

// DecodeBackup mirrors decodeBackup() from js/exchange.js, including the
// recovery archive form, partial/decisions validation, canonical digest.
func DecodeBackup(text string) (BackupPacket, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var parsed any
	if err := dec.Decode(&parsed); err != nil {
		if truncatedJSONError(text, err) {
			return BackupPacket{}, errors.New("Kopia jest prawdopodobnie ucięta. Zaimportuj pełny plik z kopią.")
		}
		return BackupPacket{}, errors.New("Nieprawidłowa składnia JSON. Sprawdź treść kopii lub wybierz plik.")
	}
	// Trailing data is a syntax error in JSON.parse.
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return BackupPacket{}, errors.New("Nieprawidłowa składnia JSON. Sprawdź treść kopii lub wybierz plik.")
		}
		if truncatedJSONError(text, err) {
			return BackupPacket{}, errors.New("Kopia jest prawdopodobnie ucięta. Zaimportuj pełny plik z kopią.")
		}
		return BackupPacket{}, errors.New("Nieprawidłowa składnia JSON. Sprawdź treść kopii lub wybierz plik.")
	}
	backup, isMap := asMap(parsed)
	if !isMap {
		return BackupPacket{}, errors.New("Nieobsługiwana wersja danych. Nie zmieniono lokalnych danych.")
	}

	// Recovery archive form.
	if format, _ := strVal(backup["format"]); format == "journal-recovery/v1" {
		transformed, err := decodeRecoveryBackup(backup)
		if err != nil {
			return BackupPacket{}, err
		}
		backup = transformed
	}

	// Partial validation.
	if _, present := backup["partial"]; present {
		exportRange, _ := strVal(backup["exportRange"])
		exportedAt, atOk := numVal(backup["exportedAt"])
		format, _ := strVal(backup["format"])
		partialVal, _ := boolVal(backup["partial"])
		valid := partialVal &&
			(exportRange == "day" || exportRange == "since") &&
			atOk && exportedAt > 0 && ValidTime(exportedAt) &&
			schemaVersionIs(backup, 4) && format != "cluster-decisions/v1"
		if !valid {
			return BackupPacket{}, errors.New("Nieprawidłowy plik częściowej kopii.")
		}
	}
	// Decisions format validation.
	if format, _ := strVal(backup["format"]); format == "cluster-decisions/v1" {
		entriesRaw, entriesOk := asSlice(backup["entries"])
		valid := schemaVersionIs(backup, 4) &&
			isNullKey(backup, "current") && isNullKey(backup, "session") &&
			entriesOk && len(entriesRaw) == 0 && isNullKey(backup, "editor")
		if !valid {
			return BackupPacket{}, errors.New("Błędna paczka decyzji.")
		}
	}
	// v4 structural validation.
	if schemaVersionIs(backup, 4) {
		if delRaw, present := backup["deletedEntries"]; present {
			list, ok := asSlice(delRaw)
			valid := ok
			if ok {
				for _, item := range list {
					s, isStr := strVal(item)
					if !isStr || s == "" {
						valid = false
						break
					}
				}
			}
			if !valid {
				return BackupPacket{}, errors.New("Błędna lista usuniętych wpisów.")
			}
		}
		collVal, collPresent := backup["collections"]
		if !collPresent {
			collVal = nil
		}
		if err := validateCollectionsObj(collVal); err != nil {
			return BackupPacket{}, err
		}
		collObj, _ := asMap(collVal)
		dictionary := map[string]bool{}
		if clustersRaw, ok := asSlice(collObj["clusters"]); ok {
			for _, rowRaw := range clustersRaw {
				row, _ := asMap(rowRaw)
				if id, ok := strVal(row["id"]); ok {
					dictionary[id] = true
				}
			}
		}
		if classRaw, ok := asSlice(collObj["classifications"]); ok {
			for _, rowRaw := range classRaw {
				row, _ := asMap(rowRaw)
				if idsRaw, ok := asSlice(row["clusterIds"]); ok {
					for _, idRaw := range idsRaw {
						id, _ := strVal(idRaw)
						if !dictionary[id] {
							return BackupPacket{}, errors.New("Przypisanie wskazuje nieznany klaster.")
						}
					}
				}
			}
		}
		manifestItems, manifestOk := asSlice(backup["manifest"])
		if !manifestOk {
			return BackupPacket{}, errors.New("Niekompletna kopia v4.")
		}
		manifestNames := map[string]bool{}
		for _, itemRaw := range manifestItems {
			item, _ := asMap(itemRaw)
			name, _ := strVal(item["name"])
			manifestNames[name] = true
			if _, has := collObj[name]; !has {
				return BackupPacket{}, errors.New("Niekompletna kopia v4.")
			}
		}
		for name := range collObj {
			if !manifestNames[name] {
				return BackupPacket{}, errors.New("Niekompletna kopia v4.")
			}
		}
	}

	deps := RealDeps()
	migrated, err := MigrateObject(backup, deps)
	if err != nil {
		return BackupPacket{}, err
	}
	incomingObj := copyObj(migrated)
	delete(incomingObj, "localTransfer")

	incoming, err := StateFromGeneric(incomingObj)
	if err != nil {
		return BackupPacket{}, err
	}

	// Events: readMetricArray((schemaVersion ?? version) >= 3 ? events : [])
	versionForEvents := float64(0)
	if v, ok := numVal(backup["schemaVersion"]); ok {
		versionForEvents = v
	} else if v, ok := numVal(backup["version"]); ok {
		versionForEvents = v
	}
	var eventsRaw any
	if versionForEvents >= 3 {
		eventsRaw = backup["events"]
	}
	events := ReadMetricArray(eventsRaw)

	var digestIncoming map[string]any
	if schemaVersionIs(backup, 4) {
		digestIncoming = incomingObj
	} else {
		digestIncoming = LegacyStateObj(incomingObj)
	}
	digest := sha256Hex(canonicalStringify(map[string]any{
		"incoming": digestIncoming,
		"events":   events,
	}))

	format, _ := strVal(backup["format"])
	return BackupPacket{
		Incoming:      incoming,
		IncomingObj:   incomingObj,
		Events:        events,
		Digest:        digest,
		DecisionsOnly: format == "cluster-decisions/v1",
		Legacy:        !schemaVersionIs(backup, 4),
	}, nil
}

func decodeRecoveryBackup(backup map[string]any) (map[string]any, error) {
	complete, _ := boolVal(backup["complete"])
	mainObj, mainIsMap := asMap(backup["main"])
	mainKey, _ := strVal(mainObj["key"])
	if !complete || !mainIsMap || mainKey != MainKey {
		return nil, errors.New("Niepełna kopia ratunkowa.")
	}
	rawStr, rawOk := strVal(mainObj["raw"])
	if !rawOk {
		return nil, errors.New("Niepełna kopia ratunkowa.")
	}
	mainParsed, err := decodeJSONAny(rawStr)
	if err != nil {
		return nil, err
	}
	mainMap, mainParsedIsMap := asMap(mainParsed)
	if !mainParsedIsMap {
		return nil, errors.New("Niepełna kopia ratunkowa.")
	}
	manifestItems, manifestOk := asSlice(mainMap["manifest"])
	if !manifestOk {
		return nil, errors.New("Niepełna kopia ratunkowa.")
	}
	archiveCollections, _ := asSlice(backup["collections"])
	collections := map[string]any{}
	for _, itemRaw := range manifestItems {
		item, _ := asMap(itemRaw)
		name, _ := strVal(item["name"])
		key, _ := strVal(item["key"])
		versionVal := item["version"]
		var rowRawValue any
		found := false
		for _, candidateRaw := range archiveCollections {
			candidate, _ := asMap(candidateRaw)
			cKey, _ := strVal(candidate["key"])
			cName, _ := strVal(candidate["name"])
			if cKey == key && cName == name && genericScalarEqual(candidate["version"], versionVal) {
				rowRawValue = candidate["raw"]
				found = true
				break
			}
		}
		rawValue, isStr := strVal(rowRawValue)
		if !found || !isStr {
			return nil, errors.New("Brak kolekcji " + name)
		}
		parsedRows, err := decodeJSONAny(rawValue)
		if err != nil {
			return nil, err
		}
		collections[name] = parsedRows
	}
	out := copyObj(mainMap)
	out["collections"] = collections
	if lt, ok := asMap(mainMap["localTransfer"]); ok {
		if deletedVal, present := lt["deleted"]; present {
			out["deletedEntries"] = deletedVal
		}
	}
	return out, nil
}

func genericScalarEqual(a, b any) bool {
	if af, ok := numVal(a); ok {
		bf, ok2 := numVal(b)
		return ok2 && af == bf
	}
	return a == b
}

// --- import planning -----------------------------------------------------------

// EntryConflict is one entry present on both sides with different content.
type EntryConflict struct {
	Local    Entry
	Incoming Entry
}

// CollectionChange is one collection row that can be added without conflict.
type CollectionChange struct {
	Name  string
	RowID string
}

// CollectionConflict is one collection row changed on both sides.
type CollectionConflict struct {
	Name         string
	RowID        string
	LocalJSON    string
	IncomingJSON string
	LocalObj     map[string]any
	IncomingObj  map[string]any
}

// Key identifies the conflict for choice maps: Name + NUL + RowID.
func (c CollectionConflict) Key() string { return c.Name + "\x00" + c.RowID }

// ImportPlan mirrors the importPlan() result from js/exchange.js.
type ImportPlan struct {
	Added               []Entry
	Conflicts           []EntryConflict
	CollectionChanges   []CollectionChange
	CollectionConflicts []CollectionConflict
	Skipped             int
	Stale               []string
	Repeated            bool
	DecisionsOnly       bool
	Legacy              bool
	Digest              string
	IncomingJournalID   string
}

func genericRowsByID(rows []any) (map[string]map[string]any, []string) {
	byID := map[string]map[string]any{}
	order := []string{}
	for _, rowRaw := range rows {
		row, ok := asMap(rowRaw)
		if !ok {
			continue
		}
		id, _ := strVal(row["id"])
		if _, exists := byID[id]; !exists {
			order = append(order, id)
		}
		byID[id] = row
	}
	return byID, order
}

func incomingCollectionsObj(packet BackupPacket) map[string]any {
	if packet.IncomingObj != nil {
		if coll, ok := asMap(packet.IncomingObj["collections"]); ok {
			return coll
		}
	}
	generic := GenericFromState(packet.Incoming)
	if coll, ok := asMap(generic["collections"]); ok {
		return coll
	}
	return map[string]any{}
}

// PlanImport mirrors importPlan() from js/exchange.js.
func PlanImport(state State, packet BackupPacket) (ImportPlan, error) {
	if packet.DecisionsOnly && packet.Incoming.JournalID != state.JournalID {
		return ImportPlan{}, errors.New("Decyzje pochodzą z innego dziennika.")
	}
	plan := ImportPlan{
		Added:               []Entry{},
		Conflicts:           []EntryConflict{},
		CollectionChanges:   []CollectionChange{},
		CollectionConflicts: []CollectionConflict{},
		Stale:               []string{},
		Repeated:            false,
		DecisionsOnly:       packet.DecisionsOnly,
		Legacy:              packet.Legacy,
		Digest:              packet.Digest,
		IncomingJournalID:   packet.Incoming.JournalID,
	}
	localEntries := map[string]Entry{}
	for _, e := range state.Entries {
		localEntries[e.ID] = e
	}
	deleted := map[string]bool{}
	if state.LocalTransfer != nil {
		for _, id := range state.LocalTransfer.Deleted {
			deleted[id] = true
		}
	}
	repeated := false
	if state.LocalTransfer != nil {
		for _, receipt := range state.LocalTransfer.Receipts {
			if receipt == packet.Digest {
				repeated = true
				break
			}
		}
	}
	plan.Repeated = repeated

	if !repeated {
		for _, entry := range packet.Incoming.Entries {
			current, exists := localEntries[entry.ID]
			if deleted[entry.ID] {
				plan.Skipped++
				continue
			}
			if !exists {
				plan.Added = append(plan.Added, entry)
				continue
			}
			localCanon := canonicalStringify(LegacyRecordObj(GenericFromEntry(current)))
			incomingCanon := canonicalStringify(LegacyRecordObj(GenericFromEntry(entry)))
			if localCanon != incomingCanon {
				plan.Conflicts = append(plan.Conflicts, EntryConflict{Local: current, Incoming: entry})
			}
		}
	}

	if !repeated {
		localColl := collectionsToGeneric(state.Collections)
		incomingCollObj := incomingCollectionsObj(packet)
		for _, name := range CollectionNames {
			var localRows []any
			if rows, ok := asSlice(localColl[name]); ok {
				localRows = rows
			}
			existing, _ := genericRowsByID(localRows)
			var incomingRows []any
			if rows, ok := asSlice(incomingCollObj[name]); ok {
				incomingRows = rows
			}
			for _, rowRaw := range incomingRows {
				row, isMap := asMap(rowRaw)
				if !isMap {
					continue
				}
				rowID, _ := strVal(row["id"])
				if packet.DecisionsOnly && name == "classifications" {
					entryRev, _ := strVal(row["entryRevision"])
					if local, exists := localEntries[rowID]; !exists || local.RevisionID != entryRev {
						plan.Stale = append(plan.Stale, rowID)
						continue
					}
				}
				prior, hasPrior := existing[rowID]
				add := false
				if !hasPrior {
					add = true
				} else {
					prevEq := genericScalarEqualLoose(row["previousRevisionId"], prior["revisionId"])
					manualBlock := false
					if name == "classifications" {
						priorOrigin, _ := strVal(prior["origin"])
						rowOrigin, _ := strVal(row["origin"])
						manualBlock = priorOrigin == "manual" && rowOrigin != "manual"
					}
					if prevEq && !manualBlock {
						add = true
					}
				}
				if add {
					plan.CollectionChanges = append(plan.CollectionChanges, CollectionChange{Name: name, RowID: rowID})
					continue
				}
				if hasPrior &&
					canonicalStringify(prior) != canonicalStringify(row) &&
					!genericScalarEqualLoose(prior["previousRevisionId"], row["revisionId"]) {
					plan.CollectionConflicts = append(plan.CollectionConflicts, CollectionConflict{
						Name:         name,
						RowID:        rowID,
						LocalJSON:    canonicalStringify(prior),
						IncomingJSON: canonicalStringify(row),
						LocalObj:     prior,
						IncomingObj:  row,
					})
				}
			}
		}
	}
	return plan, nil
}

// genericScalarEqualLoose compares JSON scalars with JS strict equality
// semantics for the shapes involved (string/null/number/missing).
func genericScalarEqualLoose(a, b any) bool {
	// Missing key arrives here as nil interface from map lookup; JS
	// undefined !== null and !== string, but undefined === undefined.
	// Callers pass row["previousRevisionId"] (nil when missing or null),
	// which conflates undefined with null — acceptable because persisted
	// rows carry explicit nulls from revise().
	if a == nil && b == nil {
		return true
	}
	if af, ok := numVal(a); ok {
		if bf, ok2 := numVal(b); ok2 {
			return af == bf
		}
		return false
	}
	as, aok := a.(string)
	bs, bok := b.(string)
	if aok && bok {
		return as == bs
	}
	return false
}

// --- import resolution ---------------------------------------------------------

// ResolveOpts mirrors the options of resolveImport().
type ResolveOpts struct {
	Desktop bool
	Recover bool
	At      float64
	Deps    Deps
}

// ResolveImport mirrors resolveImport() from js/exchange.js. choices keys:
// entry id for entry conflicts, CollectionConflict.Key() for collection
// conflicts; values "local" | "incoming".
func ResolveImport(state State, packet BackupPacket, choices map[string]string, opts ResolveOpts) (State, error) {
	plan, err := PlanImport(state, packet)
	if err != nil {
		return State{}, err
	}
	if plan.Repeated {
		return state, nil
	}
	if choices == nil {
		choices = map[string]string{}
	}

	replacements := map[string]Entry{}
	for _, conflict := range plan.Conflicts {
		choice, ok := choices[conflict.Local.ID]
		if !ok || (choice != "local" && choice != "incoming") {
			return State{}, errors.New("Wybierz wersję każdego spornego wpisu.")
		}
		if choice == "incoming" {
			replacements[conflict.Local.ID] = conflict.Incoming
		}
	}
	entries := make([]Entry, 0, len(state.Entries)+len(plan.Added))
	for _, e := range state.Entries {
		if repl, ok := replacements[e.ID]; ok {
			entries = append(entries, repl)
		} else {
			entries = append(entries, e)
		}
	}
	entries = append(entries, plan.Added...)
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].Start != entries[j].Start {
			return entries[i].Start > entries[j].Start
		}
		if entries[i].End != entries[j].End {
			return entries[i].End > entries[j].End
		}
		return PLCompare(entries[i].ID, entries[j].ID) < 0
	})

	var lt LocalTransfer
	if state.LocalTransfer != nil {
		lt = *state.LocalTransfer
		lt.Deleted = append([]string{}, state.LocalTransfer.Deleted...)
		lt.Receipts = append([]string{}, state.LocalTransfer.Receipts...)
		if state.LocalTransfer.Snapshot != nil {
			snap := *state.LocalTransfer.Snapshot
			lt.Snapshot = &snap
		}
		lt.Extra = copyExtra(state.LocalTransfer.Extra)
	}
	lt.Receipts = append(lt.Receipts, packet.Digest)
	at := opts.At
	if at == 0 {
		at = resolveDeps(opts.Deps).Now()
	}
	lt.LastImportAt = &at

	source := packet.Incoming
	if opts.Desktop && !packet.DecisionsOnly {
		// JS: at = source.partial ? source.exportedAt : source.lastBackupAt,
		// preserving null (copy the value; nil stays nil).
		var snapAt *float64
		if source.Partial {
			if source.ExportedAt != nil {
				snapAt = float64Ptr(*source.ExportedAt)
			}
		} else if source.LastBackupAt != nil {
			snapAt = float64Ptr(*source.LastBackupAt)
		}
		lt.Snapshot = &Snapshot{Current: source.Current, Session: source.Session, At: snapAt}
	}

	// Collection changes on the generic level.
	type collectionUpdate struct {
		name string
		row  map[string]any
	}
	updates := []collectionUpdate{}
	incomingCollObj := incomingCollectionsObj(packet)
	for _, change := range plan.CollectionChanges {
		if rows, ok := asSlice(incomingCollObj[change.Name]); ok {
			for _, rowRaw := range rows {
				if row, isMap := asMap(rowRaw); isMap {
					if id, _ := strVal(row["id"]); id == change.RowID {
						updates = append(updates, collectionUpdate{name: change.Name, row: row})
					}
				}
			}
		}
	}
	for _, conflict := range plan.CollectionConflicts {
		choice, ok := choices[conflict.Key()]
		if !ok || (choice != "local" && choice != "incoming") {
			return State{}, errors.New("Wybierz wersję rekordu " + conflict.Name)
		}
		if choice == "incoming" {
			updates = append(updates, collectionUpdate{name: conflict.Name, row: conflict.IncomingObj})
		}
	}

	collectionsObj := collectionsToGeneric(state.Collections)
	// Ensure every name key exists for rows we touch.
	for _, name := range CollectionNames {
		if _, present := collectionsObj[name]; !present {
			collectionsObj[name] = []any{}
		}
	}
	for _, name := range CollectionNames {
		nameUpdates := []collectionUpdate{}
		for _, u := range updates {
			if u.name == name {
				nameUpdates = append(nameUpdates, u)
			}
		}
		if len(nameUpdates) == 0 {
			continue
		}
		var existingRows []any
		if rows, ok := asSlice(collectionsObj[name]); ok {
			existingRows = rows
		}
		rowsByID := map[string]map[string]any{}
		order := []string{}
		for _, rowRaw := range existingRows {
			if row, isMap := asMap(rowRaw); isMap {
				id, _ := strVal(row["id"])
				if _, exists := rowsByID[id]; !exists {
					order = append(order, id)
				}
				rowsByID[id] = row
			}
		}
		for _, u := range nameUpdates {
			id, _ := strVal(u.row["id"])
			if _, exists := rowsByID[id]; !exists {
				order = append(order, id)
			}
			rowsByID[id] = u.row
		}
		merged := make([]any, 0, len(order))
		for _, id := range order {
			merged = append(merged, rowsByID[id])
		}
		collectionsObj[name] = merged
	}
	collections, err := collectionsFromGeneric(collectionsObj)
	if err != nil {
		return State{}, err
	}
	// Preserve name keys that were absent and untouched (collectionsFromGeneric
	// already omits them via omitempty on marshal; typed slices stay nil).

	next := state
	next.Collections = collections
	next.Entries = entries
	next.LocalTransfer = &lt

	if !packet.DecisionsOnly && !source.Partial && len(source.DeletedEntries) > 0 {
		retained := map[string]bool{}
		for _, e := range entries {
			retained[e.ID] = true
		}
		merged := []string{}
		seen := map[string]bool{}
		push := func(id string) {
			if !seen[id] {
				seen[id] = true
				merged = append(merged, id)
			}
		}
		for _, id := range lt.Deleted {
			push(id)
		}
		for _, id := range source.DeletedEntries {
			if !retained[id] {
				push(id)
			}
		}
		lt.Deleted = merged
	}

	boundEmpty := state.LocalTransfer == nil || state.LocalTransfer.BoundJournal == ""
	if !packet.Legacy && !packet.DecisionsOnly &&
		((len(state.Entries) == 0 && state.Session == nil && len(state.Manifest) == 0) ||
			(opts.Desktop && boundEmpty && len(state.Manifest) == 0)) {
		next.JournalID = source.JournalID
		lt.BoundJournal = source.JournalID
	}

	if opts.Recover {
		if opts.Desktop || state.Current != nil || len(state.Entries) > 0 || state.Session != nil {
			return State{}, errors.New("Pomiar można odtworzyć na pustym telefonie.")
		}
		next.Session = source.Session
		next.Current = source.Current
		next.Editor = source.Editor
		next.Filter = source.Filter
		next.Wake = source.Wake
		next.LastBackupAt = source.LastBackupAt
		next.TimeZone = source.TimeZone
	}

	// Re-attach lt in case branch assignments replaced the copy.
	next.LocalTransfer = &lt
	return next, nil
}
