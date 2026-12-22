package journal

import (
	"errors"
	"regexp"
	"sort"
	"strings"
)

var (
	colorPatternFold  = regexp.MustCompile(`(?i)^#[0-9a-f]{6}$`)
	sourceHashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
	dictIDPattern     = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,80}$`)
)

func isTextVal(v any) bool {
	s, ok := v.(string)
	return ok && len(s) > 0
}

func validateManifestObj(manifest any) error {
	items, ok := asSlice(manifest)
	if !ok {
		return errors.New("Brak manifestu.")
	}
	seen := map[string]bool{}
	for _, item := range items {
		m, isMap := asMap(item)
		name, nameOk := strVal(m["name"])
		version, versionOk := numVal(m["version"])
		key, keyOk := strVal(m["key"])
		if !isMap || !nameOk || !inCollectionNames(name) || !versionOk || version != 1 ||
			seen[name] || !keyOk || !strings.HasPrefix(key, DataPrefix+name+":") {
			return errors.New("Nieobsługiwana wersja lub klucz kolekcji.")
		}
		seen[name] = true
	}
	return nil
}

func inCollectionNames(name string) bool {
	for _, n := range CollectionNames {
		if n == name {
			return true
		}
	}
	return false
}

// ValidateManifest validates a typed manifest (js/collections.js
// validateManifest) via its generic form.
func ValidateManifest(manifest []ManifestItem) error {
	var v any
	if manifest == nil {
		v = nil
	} else {
		b, err := marshalNoEscape(manifest)
		if err != nil {
			return err
		}
		decoded, err := decodeJSONAny(string(b))
		if err != nil {
			return err
		}
		v = decoded
	}
	return validateManifestObj(v)
}

func validAssignmentObj(row map[string]any) bool {
	idsRaw := row["clusterIds"]
	ids, isSlice := asSlice(idsRaw)
	if !isSlice {
		return false
	}
	seen := map[string]bool{}
	idSet := map[string]bool{}
	for _, idv := range ids {
		id, isStr := strVal(idv)
		if !isStr || id == "" || seen[id] {
			return false
		}
		seen[id] = true
		idSet[id] = true
	}
	if !isTextVal(row["entryRevision"]) {
		return false
	}
	origin, _ := strVal(row["origin"])
	if origin != "manual" && origin != "ai" {
		return false
	}
	if segRaw, present := row["segments"]; present {
		kind, _ := strVal(row["kind"])
		segments, segOk := asSlice(segRaw)
		if kind != "mixed" || !segOk {
			return false
		}
		// -Infinity sentinel: the first part.from < end check must be false.
		end := -9007199254740992.0
		for _, partRaw := range segments {
			part, isMap := asMap(partRaw)
			cid, cidOk := strVal(part["clusterId"])
			from, fromOk := safeIntVal(part["from"])
			to, toOk := safeIntVal(part["to"])
			if !isMap || !cidOk || !idSet[cid] || !fromOk || !toOk ||
				float64(from) < end || to <= from {
				return false
			}
			end = float64(to)
		}
	}
	kind, _ := strVal(row["kind"])
	switch kind {
	case "single":
		return len(ids) == 1
	case "mixed":
		return len(ids) >= 2
	case "unknown":
		return len(ids) == 0
	}
	return false
}

func validBatchObj(row map[string]any) bool {
	status, _ := strVal(row["status"])
	if status != "exported" && status != "reviewed" && status != "undone" {
		return false
	}
	decided, ok := asSlice(row["decided"])
	if !ok {
		return false
	}
	for _, d := range decided {
		if !isTextVal(d) {
			return false
		}
	}
	sources, ok := asSlice(row["sources"])
	if !ok {
		return false
	}
	for _, sRaw := range sources {
		ref, isMap := asMap(sRaw)
		hash, hashOk := strVal(ref["sourceHash"])
		if !isMap || !isTextVal(ref["entryId"]) || !hashOk || !sourceHashPattern.MatchString(hash) {
			return false
		}
	}
	undoRaw, present := row["undo"]
	if !present {
		return true
	}
	undo, isSlice := asSlice(undoRaw)
	if !isSlice {
		return false
	}
	for _, cRaw := range undo {
		change, isMap := asMap(cRaw)
		if !isMap || !isTextVal(change["id"]) || !isTextVal(change["revisionId"]) {
			return false
		}
		before, hasBefore := change["before"]
		if !hasBefore || before == nil {
			// JS: change.before===null; a missing key is undefined and
			// change.before?.id===change.id is false, so require the key.
			if hasBefore && before == nil {
				continue
			}
			return false
		}
		beforeMap, beforeIsMap := asMap(before)
		beforeID, _ := strVal(beforeMap["id"])
		changeID, _ := strVal(change["id"])
		if !beforeIsMap || beforeID != changeID || !validAssignmentObj(beforeMap) {
			return false
		}
	}
	return true
}

func validateTreeObj(rows []any) error {
	parents := map[string]any{}
	rowIDs := []string{}
	for _, r := range rows {
		row, _ := asMap(r)
		id, _ := strVal(row["id"])
		rowIDs = append(rowIDs, id)
		var parent any
		if pVal, present := row["parentId"]; present && pVal != nil {
			parent = pVal
		} else {
			parent = nil
		}
		parents[id] = parent
	}
	done := map[string]bool{}
	// JS iterates the Map's string keys; simulate with the same while loop.
	for _, startID := range rowIDs {
		var id any = startID
		path := map[string]bool{}
		for id != nil {
			idStr, isStr := id.(string)
			if !isStr {
				return errors.New("Błędny klaster nadrzędny lub cykl.")
			}
			if done[idStr] {
				break
			}
			parent, exists := parents[idStr]
			if path[idStr] || !exists {
				return errors.New("Błędny klaster nadrzędny lub cykl.")
			}
			path[idStr] = true
			id = parent
		}
		for ancestor := range path {
			done[ancestor] = true
		}
	}
	return nil
}

func validateCollectionsObj(v any) error {
	obj, isMap := asMap(v)
	if !isMap {
		return errors.New("Brak kolekcji.")
	}
	orderedNames := make([]string, 0, len(obj))
	for _, name := range CollectionNames {
		if _, present := obj[name]; present {
			orderedNames = append(orderedNames, name)
		}
	}
	extraNames := []string{}
	for name := range obj {
		if !inCollectionNames(name) {
			extraNames = append(extraNames, name)
		}
	}
	sort.Strings(extraNames)
	orderedNames = append(orderedNames, extraNames...)
	for _, name := range orderedNames {
		rowsRaw := obj[name]
		if !inCollectionNames(name) {
			return errors.New("Nieznana kolekcja.")
		}
		rows, isSlice := asSlice(rowsRaw)
		if !isSlice {
			return errors.New("Nieznana kolekcja.")
		}
		ids := map[string]bool{}
		for _, rowRaw := range rows {
			row, rowIsMap := asMap(rowRaw)
			id, idOk := strVal(row["id"])
			rev, revOk := strVal(row["revisionId"])
			if !rowIsMap || !idOk || id == "" || ids[id] || !revOk || rev == "" {
				return errors.New("Błędny rekord w " + name)
			}
			ids[id] = true
			if name == "clusters" {
				cname, _ := strVal(row["name"])
				color, _ := strVal(row["color"])
				if !strIsNonBlank(cname) || !colorPatternFold.MatchString(color) {
					return errors.New("Błędny klaster.")
				}
			}
			if name == "classifications" && !validAssignmentObj(row) {
				return errors.New("Błędne przypisanie.")
			}
			if name == "ai" && !validBatchObj(row) {
				return errors.New("Błędna partia.")
			}
			if name == "clusters" {
				if aliasesRaw, present := row["aliases"]; present {
					aliases, aliasesOk := asSlice(aliasesRaw)
					bad := !aliasesOk
					if aliasesOk {
						for _, a := range aliases {
							if !isTextVal(a) {
								bad = true
								break
							}
						}
					}
					if bad {
						return errors.New("Błędne aliasy klastra.")
					}
				}
			}
		}
		if name == "clusters" {
			if err := validateTreeObj(rows); err != nil {
				return err
			}
		}
	}
	return nil
}

func strIsNonBlank(s string) bool {
	return strings.TrimSpace(s) != ""
}

// ValidateCollectionsObj validates a generic collections object
// (js/collections.js validateCollections).
func ValidateCollectionsObj(v any) error { return validateCollectionsObj(v) }

// ValidateCollections validates typed collections via their generic form.
func ValidateCollections(c Collections) error {
	return validateCollectionsObj(collectionsToGeneric(c))
}

// currentAssignmentPtr mirrors currentAssignment(): row or nil.
func currentAssignmentPtr(row *Assignment, entry *Entry) *Assignment {
	if row != nil && entry != nil && (row.Origin == "manual" || row.EntryRevision == entry.RevisionID) {
		return row
	}
	return nil
}

// CurrentAssignment reports whether assignment a is the current decision
// for entry e (manual origin, or entry revision still matches).
func CurrentAssignment(a *Assignment, e *Entry) bool {
	return currentAssignmentPtr(a, e) != nil
}

// --- revise helpers (js/collections.js revise) -------------------------------

// StampRevision computes the revise() stamps: previous pointer (nil when
// prevID is empty), fresh revision id, update timestamp.
func StampRevision(prevID string, now float64, uuid string) (prev *string, rev string, updated float64) {
	if prevID != "" {
		p := prevID
		prev = &p
	}
	return prev, uuid, now
}

// ReviseEntry copies old, replaces note/tag/blocked and stamps a revision.
func ReviseEntry(old Entry, note, tag string, blocked bool, now float64, uuid string) Entry {
	out := old
	out.Extra = copyExtra(old.Extra)
	out.AI = CloneEntryAI(old.AI)
	out.Note = note
	out.Tag = tag
	out.Blocked = blocked
	prev, rev, upd := StampRevision(old.RevisionID, now, uuid)
	out.PreviousRevisionID = prev
	out.RevisionID = rev
	out.UpdatedAt = &upd
	return out
}

// ReviseCluster copies old, applies mutate (the fields), then stamps.
func ReviseCluster(old Cluster, now float64, uuid string, mutate func(*Cluster)) Cluster {
	out := old
	out.Extra = copyExtra(old.Extra)
	if mutate != nil {
		mutate(&out)
	}
	prev, rev, upd := StampRevision(old.RevisionID, now, uuid)
	out.PreviousRevisionID = prev
	out.RevisionID = rev
	out.UpdatedAt = &upd
	return out
}

// ReviseAssignment copies old, applies mutate (the fields), then stamps.
func ReviseAssignment(old Assignment, now float64, uuid string, mutate func(*Assignment)) Assignment {
	out := old
	out.Extra = copyExtra(old.Extra)
	if mutate != nil {
		mutate(&out)
	}
	prev, rev, upd := StampRevision(old.RevisionID, now, uuid)
	out.PreviousRevisionID = prev
	out.RevisionID = rev
	out.UpdatedAt = &upd
	return out
}

// ReviseBatch copies old, applies mutate (the fields), then stamps.
func ReviseBatch(old Batch, now float64, uuid string, mutate func(*Batch)) Batch {
	out := old
	out.Extra = copyExtra(old.Extra)
	if mutate != nil {
		mutate(&out)
	}
	prev, rev, upd := StampRevision(old.RevisionID, now, uuid)
	out.PreviousRevisionID = prev
	out.RevisionID = rev
	out.UpdatedAt = &upd
	return out
}

func stampFreshCluster(c Cluster, deps Deps) Cluster {
	d := resolveDeps(deps)
	out := c
	out.PreviousRevisionID = nil
	out.RevisionID = d.NewUUID()
	now := d.Now()
	out.UpdatedAt = &now
	return out
}

// --- generations: hydrate / commit / clean (js/collections.js) ---------------

func collectionSlice(c Collections, name string) (length int, value any) {
	switch name {
	case "clusters":
		return len(c.Clusters), c.Clusters
	case "classifications":
		return len(c.Classifications), c.Classifications
	case "ai":
		return len(c.AI), c.AI
	}
	return 0, nil
}

// collJSON serializes one collection slice; empty/nil serializes as "[]".
func collJSON(c Collections, name string) string {
	n, v := collectionSlice(c, name)
	if n == 0 {
		return "[]"
	}
	return marshalStringNoEscape(v)
}

func collGenericRows(c Collections, name string) ([]any, bool) {
	_, v := collectionSlice(c, name)
	if v == nil {
		return nil, false
	}
	b, err := marshalNoEscape(v)
	if err != nil {
		return nil, false
	}
	decoded, err := decodeJSONAny(string(b))
	if err != nil {
		return nil, false
	}
	rows, _ := decoded.([]any)
	return rows, rows != nil
}

// Hydrate fills root.Collections from the manifest generation keys
// (js/collections.js hydrate).
func Hydrate(kv KV, root State) (State, error) {
	if kv == nil {
		return State{}, errors.New("Brak kolekcji.")
	}
	if err := ValidateManifest(root.Manifest); err != nil {
		return State{}, err
	}
	collectionsObj := map[string]any{}
	for _, item := range root.Manifest {
		raw := kv.Get(item.Key)
		if raw == nil {
			return State{}, errors.New("Brakuje kolekcji " + item.Name)
		}
		parsed, err := decodeJSONAny(*raw)
		if err != nil {
			return State{}, err
		}
		collectionsObj[item.Name] = parsed
	}
	if err := validateCollectionsObj(collectionsObj); err != nil {
		return State{}, err
	}
	obj := GenericFromState(root)
	obj["collections"] = collectionsObj
	return StateFromGeneric(obj)
}

// CleanGenerations removes generation keys not referenced by manifest
// (js/collections.js cleanGenerations).
func CleanGenerations(kv KV, manifest []ManifestItem) {
	active := map[string]bool{}
	for _, item := range manifest {
		active[item.Key] = true
	}
	for _, key := range kv.Keys() {
		if strings.HasPrefix(key, DataPrefix) && !active[key] {
			kv.Remove(key)
		}
	}
}

func rawEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func rawStringCopy(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// commitGenerationsDeps is commitGenerations with injectable Deps. It also
// returns the updated next state (JS mutates next via Object.assign).
func commitGenerationsDeps(kv KV, previous *State, next State, expectedRaw *string, deps Deps) (string, State, error) {
	if kv == nil {
		return "", next, errors.New("Dziennik zmienił się podczas zapisu.")
	}
	d := resolveDeps(deps)
	failChanged := errors.New("Dziennik zmienił się podczas zapisu.")
	if !rawEqual(kv.Get(MainKey), expectedRaw) {
		return "", next, failChanged
	}
	manifest := []ManifestItem{}
	manifestGeneric := []any{}
	written := []string{}
	cleanup := func() {
		for _, k := range written {
			kv.Remove(k)
		}
	}

	for _, name := range CollectionNames {
		length, _ := collectionSlice(next.Collections, name)
		if length == 0 {
			continue
		}
		var old *ManifestItem
		if previous != nil {
			for i := range previous.Manifest {
				if previous.Manifest[i].Name == name {
					old = &previous.Manifest[i]
					break
				}
			}
		}
		// JS reuses the generation by row-array identity; Go compares the
		// serialized bytes of the previous and next slices instead.
		if old != nil && previous != nil && collJSON(previous.Collections, name) == collJSON(next.Collections, name) {
			manifest = append(manifest, *old)
			manifestGeneric = append(manifestGeneric, map[string]any{
				"name": old.Name, "version": float64(old.Version), "key": old.Key,
			})
			continue
		}
		rowsGeneric, _ := collGenericRows(next.Collections, name)
		if rowsGeneric == nil {
			rowsGeneric = []any{}
		}
		if err := validateCollectionsObj(map[string]any{name: rowsGeneric}); err != nil {
			cleanup()
			return "", next, err
		}
		key := DataPrefix + name + ":" + d.NewUUID()
		if err := kv.Set(key, collJSON(next.Collections, name)); err != nil {
			cleanup()
			return "", next, err
		}
		written = append(written, key)
		item := ManifestItem{Name: name, Version: 1, Key: key}
		manifest = append(manifest, item)
		manifestGeneric = append(manifestGeneric, map[string]any{
			"name": name, "version": float64(1), "key": key,
		})
	}

	revision := d.NewUUID()
	rootObj := GenericFromState(next)
	delete(rootObj, "collections")
	rootObj["revision"] = revision
	rootObj["manifest"] = manifestGeneric
	raw := marshalStringNoEscape(rootObj)

	if !rawEqual(kv.Get(MainKey), expectedRaw) {
		cleanup()
		return "", next, failChanged
	}
	if err := kv.Set(MainKey, raw); err != nil {
		cleanup()
		return "", next, err
	}
	updated := next
	updated.Manifest = manifest
	updated.Revision = revision
	return raw, updated, nil
}

// CommitGenerations publishes collection generations and then the root
// state (js/collections.js commitGenerations). Use of the returned raw
// string carries the new revision; to observe the updated manifest, use
// Store.Save or parse the returned raw.
func CommitGenerations(kv KV, previous *State, next State, expectedRaw *string) (string, error) {
	raw, _, err := commitGenerationsDeps(kv, previous, next, expectedRaw, RealDeps())
	return raw, err
}

// CommitGenerationsDeps is CommitGenerations with injectable Deps; it also
// returns the updated next state (manifest/revision assigned, as JS does
// via Object.assign on the passed object).
func CommitGenerationsDeps(kv KV, previous *State, next State, expectedRaw *string, deps Deps) (string, State, error) {
	return commitGenerationsDeps(kv, previous, next, expectedRaw, deps)
}
