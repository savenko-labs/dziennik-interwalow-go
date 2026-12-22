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

func cloneSession(s *Session) *Session {
	if s == nil {
		return nil
	}
	out := *s
	if s.End != nil {
		end := *s.End
		out.End = &end
	}
	return &out
}

func cloneRunning(r *Running) *Running {
	if r == nil {
		return nil
	}
	out := *r
	return &out
}

func appendTakeoverReceipt(lt *LocalTransfer, receipt string) {
	for _, r := range lt.Receipts {
		if r == receipt {
			return
		}
	}
	lt.Receipts = append(lt.Receipts, receipt)
}

// ResolveImport mirrors resolveImport() from js/exchange.js.
func ResolveImport(state State, packet BackupPacket, choices ImportChoices, mode ImportMode, at float64, deps Deps) (State, error) {
	plan, err := PlanImportMode(state, packet, mode)
	if err != nil {
		return State{}, err
	}
	window := mode == ImportMerge && !packet.Incoming.Partial && !packet.DecisionsOnly
	if plan.Repeated {
		if !plan.AdoptTimer {
			return state, nil
		}
		// Adoption-only retry: the packet was already imported, but the
		// timer could not be taken over then (the local journal was
		// running). Entries and collections stay untouched; do not record
		// the packet digest again.
		next := state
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
		next.Session = cloneSession(packet.Incoming.Session)
		next.Current = cloneRunning(packet.Incoming.Current)
		next.Editor = nil
		appendTakeoverReceipt(&lt, takeoverReceiptFor(packet.Incoming.Session.Start, packet.Incoming.Current.Start))
		if at == 0 {
			at = resolveDeps(deps).Now()
		}
		lt.LastImportAt = &at
		next.LocalTransfer = &lt
		if err := ValidateBaseObj(GenericFromState(next)); err != nil {
			return State{}, err
		}
		return next, nil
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
	if window {
		// Base entries follow the incoming snapshot: replaced by the
		// incoming version or dropped when absent from it. Protected
		// entries keep the conflict-replacement logic below.
		base, _ := windowSets(state, packet)
		deletedLocal := map[string]bool{}
		if state.LocalTransfer != nil {
			for _, id := range state.LocalTransfer.Deleted {
				deletedLocal[id] = true
			}
		}
		incomingByID := map[string]Entry{}
		for _, e := range packet.Incoming.Entries {
			if !deletedLocal[e.ID] {
				incomingByID[e.ID] = e
			}
		}
		for _, e := range state.Entries {
			if base[e.ID] {
				if inc, ok := incomingByID[e.ID]; ok {
					entries = append(entries, inc)
				}
				continue
			}
			if repl, ok := replacements[e.ID]; ok {
				entries = append(entries, repl)
			} else {
				entries = append(entries, e)
			}
		}
	} else {
		for _, e := range state.Entries {
			if repl, ok := replacements[e.ID]; ok {
				entries = append(entries, repl)
			} else {
				entries = append(entries, e)
			}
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

	// AI enrichment: invalid blocks are dropped (never stored); planned
	// updates install the incoming ai onto the surviving local entry
	// without touching revision fields; a nil/empty incoming ai preserves
	// a real local block (window replacement must not erase it).
	for i := range entries {
		if entries[i].AI != nil && ValidateEntryAI(entries[i].AI) != "" {
			entries[i].AI = nil
		}
	}
	byID := map[string]int{}
	for i := range entries {
		byID[entries[i].ID] = i
	}
	localByID := map[string]Entry{}
	for _, e := range state.Entries {
		localByID[e.ID] = e
	}
	// In window mode a base entry is replaced wholesale by the incoming
	// snapshot. For enriched entries the local core (note/times/tag/
	// blocked and revision stamps) must survive: only ai is applied.
	var baseSet map[string]bool
	if window {
		baseSet, _ = windowSets(state, packet)
	}
	for _, upd := range plan.AIUpdates {
		if idx, ok := byID[upd.ID]; ok {
			entries[idx].AI = CloneEntryAI(upd.AI)
			if baseSet[upd.ID] {
				if local, hasLocal := localByID[upd.ID]; hasLocal {
					entries[idx].Start = local.Start
					entries[idx].End = local.End
					entries[idx].Note = local.Note
					entries[idx].Tag = local.Tag
					entries[idx].Blocked = local.Blocked
					entries[idx].RevisionID = local.RevisionID
					entries[idx].PreviousRevisionID = local.PreviousRevisionID
					entries[idx].UpdatedAt = local.UpdatedAt
				}
			}
		}
	}
	incomingIDs := map[string]bool{}
	for _, e := range packet.Incoming.Entries {
		incomingIDs[e.ID] = true
	}
	for i := range entries {
		if !IsEmptyEntryAI(entries[i].AI) {
			continue
		}
		local, hasLocal := localByID[entries[i].ID]
		if hasLocal && incomingIDs[entries[i].ID] && !IsEmptyEntryAI(local.AI) {
			entries[i].AI = CloneEntryAI(local.AI)
		}
	}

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

	// Classifications describe entry IDs (Assignment.ID); drop rows for
	// entries that did not survive the merge.
	if mode == ImportMerge && !packet.DecisionsOnly && len(next.Collections.Classifications) > 0 {
		finalIDs := map[string]bool{}
		for _, e := range entries {
			finalIDs[e.ID] = true
		}
		filtered := make([]Assignment, 0, len(next.Collections.Classifications))
		for _, row := range next.Collections.Classifications {
			if finalIDs[row.ID] {
				filtered = append(filtered, row)
			}
		}
		next.Collections.Classifications = filtered
	}

	if !packet.DecisionsOnly && !source.Partial &&
		(len(source.DeletedEntries) > 0 || (window && len(plan.Removals) > 0)) {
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
		for _, id := range plan.Removals {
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

	adoptPair := mode == ImportMerge && !packet.DecisionsOnly &&
		state.Current == nil && source.Current != nil && source.Session != nil &&
		!hasTakeoverReceipt(state, packet)
	if adoptPair {
		next.Session = cloneSession(source.Session)
		next.Current = cloneRunning(source.Current)
		next.Editor = nil
		appendTakeoverReceipt(&lt, takeoverReceiptFor(source.Session.Start, source.Current.Start))
	} else if window && next.Editor != nil {
		for _, id := range plan.Removals {
			if id == *next.Editor {
				next.Editor = nil
				break
			}
		}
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
	if adoptPair {
		if err := ValidateBaseObj(GenericFromState(next)); err != nil {
			return State{}, err
		}
	}
	return next, nil
}
