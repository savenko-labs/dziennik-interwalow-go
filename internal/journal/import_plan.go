package journal

import (
	"errors"
	"fmt"
)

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

// ImportPlan mirrors the importPlan() result from js/exchange.js, plus the
// phone-window fields: the export instant bounding the incoming snapshot,
// the base entries the window rule may replace/remove, and timer takeover.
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
	// ExportInstant is the instant the incoming snapshot was exported;
	// local changes after it are protected from the window rule.
	ExportInstant float64
	// IncomingRunning reports whether the incoming snapshot has a running
	// measurement; the starts are 0 when absent.
	IncomingRunning      bool
	IncomingCurrentStart float64
	IncomingSessionStart float64
	// Removals lists local base-set entry IDs absent from the incoming
	// snapshot, in local entry order (window mode only, never repeated).
	Removals []string
	// ProtectedConflicts counts conflicts on entries edited after export.
	ProtectedConflicts int
	// AdoptTimer reports that resolving should adopt the incoming running
	// pair (session+current) onto a local journal without one.
	AdoptTimer bool
	// AIUpdates are incoming entries whose valid, non-empty ai block must
	// be applied onto the matching local entry (same id) without touching
	// note/times/tag/blocked or the entry revision. AI-only differences
	// never become conflicts.
	AIUpdates []Entry
	// AIIgnoredCoreDiff counts AI updates whose incoming core fields
	// (note/start/end/tag/blocked) also differed and were ignored in
	// favor of the local entry.
	AIIgnoredCoreDiff int
	// AIInvalid counts matched entries whose ai block was invalid and
	// therefore skipped (data stays intact, count shown in preview).
	AIInvalid int
}

// coreCanonWithoutAI is the conflict comparison with the ai block stripped:
// an ai-only difference is enrichment, not a conflict.
func coreCanonWithoutAI(e Entry) string {
	generic := GenericFromEntry(e)
	delete(generic, "ai")
	return canonicalStringify(LegacyRecordObj(generic))
}

// exportInstant returns when the incoming snapshot was taken: exportedAt
// (when positive), else lastBackupAt, else the newest incoming entry end,
// else 0.
func exportInstant(incoming State) float64 {
	if incoming.ExportedAt != nil && *incoming.ExportedAt > 0 {
		return *incoming.ExportedAt
	}
	if incoming.LastBackupAt != nil {
		return *incoming.LastBackupAt
	}
	maxEnd := 0.0
	for _, e := range incoming.Entries {
		if e.End > maxEnd {
			maxEnd = e.End
		}
	}
	return maxEnd
}

// windowSets partitions local entries by the export instant E of the
// packet: an entry is protected when it was changed after export (End or
// UpdatedAt past E, UpdatedAt falling back to End), otherwise it is in the
// base set the incoming snapshot may replace or remove.
func windowSets(state State, packet BackupPacket) (base, protected map[string]bool) {
	e := exportInstant(packet.Incoming)
	base = map[string]bool{}
	protected = map[string]bool{}
	for _, entry := range state.Entries {
		upd := entry.End
		if entry.UpdatedAt != nil {
			upd = *entry.UpdatedAt
		}
		if entry.End > e || upd > e {
			protected[entry.ID] = true
		} else {
			base[entry.ID] = true
		}
	}
	return base, protected
}

func takeoverReceiptFor(sessionStart, currentStart float64) string {
	return fmt.Sprintf("takeover:%d:%d", int64(sessionStart), int64(currentStart))
}

func hasTakeoverReceipt(state State, packet BackupPacket) bool {
	if state.LocalTransfer == nil || packet.Incoming.Session == nil || packet.Incoming.Current == nil {
		return false
	}
	receipt := takeoverReceiptFor(packet.Incoming.Session.Start, packet.Incoming.Current.Start)
	for _, r := range state.LocalTransfer.Receipts {
		if r == receipt {
			return true
		}
	}
	return false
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

// PlanImport mirrors importPlan() from js/exchange.js with merge semantics.
func PlanImport(state State, packet BackupPacket) (ImportPlan, error) {
	return PlanImportMode(state, packet, ImportMerge)
}

// PlanImportMode is PlanImport parameterized by import mode. The window
// rule (replace/remove base entries, conflicts only for protected ones)
// applies only to a full merge onto the phone journal.
func PlanImportMode(state State, packet BackupPacket, mode ImportMode) (ImportPlan, error) {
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
		ExportInstant:       exportInstant(packet.Incoming),
		IncomingRunning:     packet.Incoming.Current != nil,
		Removals:            []string{},
	}
	if packet.Incoming.Current != nil {
		plan.IncomingCurrentStart = packet.Incoming.Current.Start
	}
	if packet.Incoming.Session != nil {
		plan.IncomingSessionStart = packet.Incoming.Session.Start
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

	// Timer takeover is computed regardless of repetition: a repeated
	// packet whose timer was never adopted (local was running then) can
	// still adopt it on a later retry. Once a takeover receipt for this
	// pair exists, no packet may adopt the same pair again.
	plan.AdoptTimer = mode == ImportMerge && !packet.DecisionsOnly &&
		state.Current == nil && packet.Incoming.Current != nil && packet.Incoming.Session != nil &&
		!hasTakeoverReceipt(state, packet)

	window := mode == ImportMerge && !packet.Incoming.Partial && !packet.DecisionsOnly
	var base, protected map[string]bool
	if window {
		base, protected = windowSets(state, packet)
	}

	if !repeated {
		incomingIDs := map[string]bool{}
		for _, entry := range packet.Incoming.Entries {
			current, exists := localEntries[entry.ID]
			if deleted[entry.ID] {
				plan.Skipped++
				continue
			}
			// Only a non-skipped incoming entry keeps its local base-set
			// counterpart from being counted as a removal.
			incomingIDs[entry.ID] = true
			if !exists {
				plan.Added = append(plan.Added, entry)
				continue
			}
			// AI enrichment applies onto the local entry in every mode,
			// including when the core also conflicts (the local core then
			// stays unless the user picks the incoming core).
			if entry.AI != nil && !IsEmptyEntryAI(entry.AI) {
				if ValidateEntryAI(entry.AI) == "" {
					plan.AIUpdates = append(plan.AIUpdates, entry)
					if coreCanonWithoutAI(current) != coreCanonWithoutAI(entry) {
						plan.AIIgnoredCoreDiff++
					}
				} else {
					plan.AIInvalid++
				}
			}
			if window && base[entry.ID] {
				// Unchanged since export: resolving replaces it with the
				// incoming version without a conflict.
				continue
			}
			localCanon := coreCanonWithoutAI(current)
			incomingCanon := coreCanonWithoutAI(entry)
			if localCanon != incomingCanon {
				plan.Conflicts = append(plan.Conflicts, EntryConflict{Local: current, Incoming: entry})
				if window && protected[entry.ID] {
					plan.ProtectedConflicts++
				}
			}
		}
		if window {
			for _, entry := range state.Entries {
				if base[entry.ID] && !incomingIDs[entry.ID] {
					plan.Removals = append(plan.Removals, entry.ID)
				}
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
