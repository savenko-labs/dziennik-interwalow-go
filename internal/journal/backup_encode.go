package journal

// EncodeBackup mirrors encodeBackup() from js/exchange.js: strips
// localTransfer, keeps only non-empty collections, upgrades entries.
// Every exported entry carries an ai template (when it has none) and the
// file carries an aiGuide hint, so it is self-describing for an external AI.
func EncodeBackup(state State, at float64, events []any) string {
	return encodeBackup(state, at, events, true)
}

func encodeBackupEntry(e Entry) map[string]any {
	upgraded := UpgradeEntry(e)
	generic := GenericFromEntry(upgraded)
	if upgraded.AI == nil || IsEmptyEntryAI(upgraded.AI) {
		// One canonical empty shape keeps the packet digest stable
		// across encode/decode round-trips.
		generic["ai"] = AITemplateObj()
	} else {
		ensureAITemplate(generic)
	}
	return generic
}

func encodeBackup(state State, at float64, events []any, withGuide bool) string {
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
		entries = append(entries, encodeBackupEntry(e))
	}
	obj["entries"] = entries
	if withGuide {
		obj["aiGuide"] = AIGuideObj()
	}
	obj["lastBackupAt"] = at
	obj["exportedAt"] = at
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
	selected := partialSelection(state, rangeStr, at)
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
		entries = append(entries, encodeBackupEntry(e))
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
		"aiGuide":        AIGuideObj(),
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
	return encodeBackup(temp, at, []any{}, false)
}
