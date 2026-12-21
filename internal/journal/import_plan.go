package journal

import "errors"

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
