package journal

import (
	"errors"
	"sort"
)

// ImportMode names how a backup is resolved. The three modes are
// mutually exclusive by construction: the old Desktop/Recover boolean
// pair also allowed the always-invalid desktop+recover combination.
type ImportMode int

const (
	// ImportMerge merges the packet into a phone journal: no desktop
	// snapshot, journal adoption only into an empty journal.
	ImportMerge ImportMode = iota
	// ImportMergeDesktop merges into the desktop journal: additionally
	// stores a desktop snapshot and adopts the incoming journal id into
	// an unbound journal.
	ImportMergeDesktop
	// ImportRecover restores a running measurement onto an empty phone:
	// adopts session/current/editor/filter/wake/lastBackupAt/timeZone
	// from the source; refuses when the local journal is not empty.
	ImportRecover
)

// EntryChoice is the resolution of one entry conflict, keyed by entry id.
type EntryChoice string

const (
	EntryKeepLocal    EntryChoice = "local"
	EntryTakeIncoming EntryChoice = "incoming"
)

// CollectionChoice is the resolution of one collection conflict, keyed by
// CollectionConflict.Key().
type CollectionChoice string

const (
	CollectionKeepLocal    CollectionChoice = "local"
	CollectionTakeIncoming CollectionChoice = "incoming"
)

// ImportChoices holds the per-conflict decisions for ResolveImport.
// Entry conflicts and collection conflicts are separate namespaces, hence
// two typed maps; a missing or invalid choice is an error.
type ImportChoices struct {
	Entries     map[string]EntryChoice
	Collections map[string]CollectionChoice
}

// ResolveImport mirrors resolveImport() from js/exchange.js.
func ResolveImport(state State, packet BackupPacket, choices ImportChoices, mode ImportMode, at float64, deps Deps) (State, error) {
	plan, err := PlanImport(state, packet)
	if err != nil {
		return State{}, err
	}
	if plan.Repeated {
		return state, nil
	}
	replacements := map[string]Entry{}
	for _, conflict := range plan.Conflicts {
		choice, ok := choices.Entries[conflict.Local.ID]
		if !ok || (choice != EntryKeepLocal && choice != EntryTakeIncoming) {
			return State{}, errors.New("Wybierz wersję każdego spornego wpisu.")
		}
		if choice == EntryTakeIncoming {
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
	if at == 0 {
		at = resolveDeps(deps).Now()
	}
	lt.LastImportAt = &at

	source := packet.Incoming
	if mode == ImportMergeDesktop && !packet.DecisionsOnly {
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
		choice, ok := choices.Collections[conflict.Key()]
		if !ok || (choice != CollectionKeepLocal && choice != CollectionTakeIncoming) {
			return State{}, errors.New("Wybierz wersję rekordu " + conflict.Name)
		}
		if choice == CollectionTakeIncoming {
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
			(mode == ImportMergeDesktop && boundEmpty && len(state.Manifest) == 0)) {
		next.JournalID = source.JournalID
		lt.BoundJournal = source.JournalID
	}

	if mode == ImportRecover {
		if state.Current != nil || len(state.Entries) > 0 || state.Session != nil {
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
