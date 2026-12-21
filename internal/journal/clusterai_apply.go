package journal

import "errors"

// Applying an AI review to collections, and undoing a batch.

func candidateChoice(choices map[string]string, index int, clusterID string) string {
	if v, ok := choices["cand:"+itoa(index)]; ok {
		return v
	}
	// Fallback to the JS keying (cluster id) for compatibility.
	return choices[clusterID]
}

func rowChoice(choices map[string]string, entryID string) string {
	if v, ok := choices["entry:"+entryID]; ok {
		return v
	}
	return choices[entryID]
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	neg := i < 0
	if neg {
		i = -i
	}
	digits := []byte{}
	for i > 0 {
		digits = append([]byte{byte('0' + i%10)}, digits...)
		i /= 10
	}
	if neg {
		return "-" + string(digits)
	}
	return string(digits)
}

func orderedAssignmentMap(rows []Assignment) (map[string]Assignment, []string) {
	byID := map[string]Assignment{}
	order := []string{}
	for _, r := range rows {
		if _, exists := byID[r.ID]; !exists {
			order = append(order, r.ID)
		}
		byID[r.ID] = r
	}
	return byID, order
}

func orderedClusterMap(rows []Cluster) (map[string]Cluster, []string) {
	byID := map[string]Cluster{}
	order := []string{}
	for _, r := range rows {
		if _, exists := byID[r.ID]; !exists {
			order = append(order, r.ID)
		}
		byID[r.ID] = r
	}
	return byID, order
}

// ApplyReview transliterates applyReview() from js/cluster-ai.js. Choice
// keys: "cand:<index>" for dictionary candidates and "entry:<entryId>" for
// proposal rows (the bare cluster/entry ids from JS are also accepted).
// Values: candidates "accept"/other (decided only), rows
// "accept" | "reject" | "pick:<clusterId>".
func ApplyReview(state State, review *ReviewResult, choices map[string]string, deps Deps) (Collections, error) {
	if review == nil {
		return Collections{}, errors.New("Brak przeglądu partii.")
	}
	d := resolveDeps(deps)
	if choices == nil {
		choices = map[string]string{}
	}
	assignments, assignmentOrder := orderedAssignmentMap(state.Collections.Classifications)
	clusters, clusterOrder := orderedClusterMap(state.Collections.Clusters)
	setCluster := func(c Cluster) {
		if _, exists := clusters[c.ID]; !exists {
			clusterOrder = append(clusterOrder, c.ID)
		}
		clusters[c.ID] = c
	}
	setAssignment := func(a Assignment) {
		if _, exists := assignments[a.ID]; !exists {
			assignmentOrder = append(assignmentOrder, a.ID)
		}
		assignments[a.ID] = a
	}

	decided := []string{}
	decidedSet := map[string]bool{}
	addDecided := func(id string) {
		if !decidedSet[id] {
			decidedSet[id] = true
			decided = append(decided, id)
		}
	}
	for _, id := range review.Batch.Decided {
		addDecided(id)
	}
	undo := []UndoChange{}
	undo = append(undo, review.Batch.Undo...)

	dictByID := map[string]DictEntry{}
	for _, e := range review.Dictionary {
		dictByID[e.ID] = e
	}

	for i, cand := range review.Candidates {
		choice := candidateChoice(choices, i, cand.Cluster.ID)
		if cand.Blocked != "" || choice == "" {
			continue
		}
		addDecided(cand.Cluster.ID)
		if choice == "accept" {
			var cluster Cluster
			if existing, exists := clusters[cand.Cluster.ID]; exists {
				// JS revise(null, fullCluster) keeps the full record.
				cluster = stampFreshCluster(existing, d)
			} else {
				cluster = stampFreshCluster(Cluster{
					ID: cand.Cluster.ID, Name: cand.Cluster.Name, Color: cand.Cluster.Color,
				}, d)
			}
			setCluster(cluster)
		}
	}

	for _, row := range review.Rows {
		choice := rowChoice(choices, row.Proposal.EntryID)
		if row.Blocked != "" || choice == "" {
			continue
		}
		addDecided(row.Proposal.EntryID)
		if choice == "reject" {
			continue
		}
		corrected := choice != "accept"
		var clusterIDs []string
		kind := row.Proposal.Kind
		origin := "ai"
		if corrected {
			clusterIDs = []string{pickClusterID(choice)}
			kind = "single"
			origin = "manual"
		} else {
			clusterIDs = append([]string{}, row.Proposal.ClusterIDs...)
		}
		for _, id := range clusterIDs {
			dictEntry, exists := dictByID[id]
			if !exists {
				return Collections{}, errors.New("Nieznany klaster.")
			}
			if _, has := clusters[id]; !has {
				setCluster(stampFreshCluster(Cluster{
					ID: dictEntry.ID, Name: dictEntry.Name, Color: dictEntry.Color,
				}, d))
			}
		}
		old, hasOld := assignments[row.Proposal.EntryID]
		batchID := review.Batch.ID
		newAssignment := ReviseAssignment(old, d.Now(), d.NewUUID(), func(a *Assignment) {
			a.ID = row.Proposal.EntryID
			a.Kind = kind
			a.ClusterIDs = clusterIDs
			a.Segments = nil
			a.EntryRevision = row.Entry.RevisionID
			a.Origin = origin
			a.BatchID = &batchID
			a.SourceHash = row.Proposal.SourceHash
			a.Quote = row.Proposal.Quote
			a.Reason = row.Proposal.Reason
		})
		if !hasOld {
			// revise(old===undefined,...) in JS spreads nothing; typed
			// zero old is equivalent, but PreviousRevisionID must be null.
			newAssignment.PreviousRevisionID = nil
		}
		var beforePtr *Assignment
		if hasOld {
			beforeCopy := old
			beforePtr = &beforeCopy
		}
		undo = append(undo, UndoChange{
			ID:         newAssignment.ID,
			RevisionID: newAssignment.RevisionID,
			Before:     beforePtr,
		})
		setAssignment(newAssignment)
	}

	newBatch := ReviseBatch(review.Batch, d.Now(), d.NewUUID(), func(b *Batch) {
		b.Decided = decided
		b.Undo = undo
		b.Status = "reviewed"
	})

	clustersOut := make([]Cluster, 0, len(clusterOrder))
	for _, id := range clusterOrder {
		clustersOut = append(clustersOut, clusters[id])
	}
	assignmentsOut := make([]Assignment, 0, len(assignmentOrder))
	for _, id := range assignmentOrder {
		assignmentsOut = append(assignmentsOut, assignments[id])
	}
	aiOut := make([]Batch, len(state.Collections.AI))
	for i, b := range state.Collections.AI {
		if b.ID == newBatch.ID {
			aiOut[i] = newBatch
		} else {
			aiOut[i] = b
		}
	}
	out := state.Collections
	out.Extra = copyExtra(state.Collections.Extra)
	out.Clusters = clustersOut
	out.Classifications = assignmentsOut
	out.AI = aiOut
	return out, nil
}

func pickClusterID(choice string) string {
	if len(choice) >= 5 {
		return choice[5:]
	}
	return ""
}

// UndoBatch transliterates undoBatch() from js/cluster-ai.js, including
// the generic revise merge quirk for missing `before` rows.
func UndoBatch(collections Collections, batch Batch, deps Deps) Collections {
	d := resolveDeps(deps)
	assignments, assignmentOrder := orderedAssignmentMap(collections.Classifications)
	setAssignment := func(a Assignment) {
		if _, exists := assignments[a.ID]; !exists {
			assignmentOrder = append(assignmentOrder, a.ID)
		}
		assignments[a.ID] = a
	}

	for _, change := range batch.Undo {
		current, exists := assignments[change.ID]
		if !exists {
			continue
		}
		if current.RevisionID != change.RevisionID || current.Origin == "manual" {
			continue
		}
		// Generic merge: current object overlaid with before's present
		// fields (or the JS defaults when before is null).
		curObj := AssignmentToObj(current)
		var fieldsObj map[string]any
		if change.Before == nil {
			fieldsObj = map[string]any{
				"id":         change.ID,
				"kind":       "unknown",
				"clusterIds": []any{},
				"origin":     "ai",
				"batchId":    nil,
				"quote":      "",
				"reason":     "",
			}
		} else {
			fieldsObj = AssignmentToObj(*change.Before)
		}
		merged := make(map[string]any, len(curObj))
		for k, v := range curObj {
			merged[k] = v
		}
		for k, v := range fieldsObj {
			merged[k] = v
		}
		mergedAssignment, err := AssignmentFromObj(merged)
		if err != nil {
			continue
		}
		stamped := ReviseAssignment(current, d.Now(), d.NewUUID(), func(a *Assignment) {
			*a = mergedAssignment
		})
		setAssignment(stamped)
	}

	assignmentsOut := make([]Assignment, 0, len(assignmentOrder))
	for _, id := range assignmentOrder {
		assignmentsOut = append(assignmentsOut, assignments[id])
	}
	aiOut := make([]Batch, len(collections.AI))
	for i, b := range collections.AI {
		if b.ID == batch.ID {
			aiOut[i] = ReviseBatch(b, d.Now(), d.NewUUID(), func(bb *Batch) {
				bb.Undo = []UndoChange{}
				bb.Status = "undone"
			})
		} else {
			aiOut[i] = b
		}
	}
	out := collections
	out.Extra = copyExtra(collections.Extra)
	out.Classifications = assignmentsOut
	out.AI = aiOut
	return out
}
