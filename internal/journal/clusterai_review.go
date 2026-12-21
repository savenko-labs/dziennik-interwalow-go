package journal

import (
	"errors"
	"strings"
)

// Proposal is one validated classification proposal from an AI response.
type Proposal struct {
	EntryID    string
	SourceHash string
	Quote      string
	Kind       string
	Reason     string
	ClusterIDs []string
}

// DictEntry is one dictionary cluster {id, name, color}.
type DictEntry struct {
	ID    string
	Name  string
	Color string
}

// Candidate is a dictionary-only review candidate.
type Candidate struct {
	Cluster DictEntry
	Blocked string
}

// ReviewRow is one reviewed proposal row.
type ReviewRow struct {
	EntryID  string
	Entry    Entry
	Found    bool
	Proposal Proposal
	Blocked  string
}

// ReviewResult mirrors the reviewResponse() result.
type ReviewResult struct {
	Batch      Batch
	Dictionary []DictEntry
	Candidates []Candidate
	Rows       []ReviewRow
}

// ReviewResponse transliterates reviewResponse(state, text): the batch is
// looked up in state.Collections.AI by the response's batchId.
func ReviewResponse(state State, text string) (*ReviewResult, error) {
	return reviewResponseInternal(state, text, nil)
}

// ReviewResponseForBatch is ReviewResponse with an explicit batch (the
// response batchId is not consulted for lookup).
func ReviewResponseForBatch(state State, batch Batch, text string) (*ReviewResult, error) {
	return reviewResponseInternal(state, text, &batch)
}

func reviewResponseInternal(state State, text string, batchOverride *Batch) (*ReviewResult, error) {
	if len(text) > proposalResponseLimit {
		return nil, errors.New("Odpowiedź przekracza 4 MB.")
	}
	parsed, err := decodeJSONAny(text)
	if err != nil {
		return nil, err
	}
	data, isMap := asMap(parsed)
	format, _ := strVal(data["format"])
	dictionaryRaw, dictIsSlice := asSlice(data["dictionary"])
	proposalsRaw, propIsSlice := asSlice(data["proposals"])
	if !isMap || format != "cluster-proposal/v1" || !dictIsSlice || !propIsSlice {
		return nil, errors.New("Błędny format odpowiedzi.")
	}

	var batch Batch
	if batchOverride != nil {
		batch = *batchOverride
	} else {
		batchID, _ := strVal(data["batchId"])
		found := false
		for _, b := range state.Collections.AI {
			if b.ID == batchID {
				batch = b
				found = true
				break
			}
		}
		if !found {
			return nil, errors.New("Nie znaleziono zapisanej partii żądania.")
		}
	}

	expected := map[string]string{}
	for _, src := range batch.Sources {
		expected[src.EntryID] = src.SourceHash
	}
	wantProposals := len(expected)
	if batch.DictionaryOnly {
		wantProposals = 0
	}
	if wantProposals != len(proposalsRaw) {
		return nil, errors.New("Niepełna odpowiedź dla partii.")
	}

	// Dictionary: initial clusters in order, new entries appended.
	dictOrder := []DictEntry{}
	dictByID := map[string]DictEntry{}
	for _, c := range state.Collections.Clusters {
		entry := DictEntry{ID: c.ID, Name: c.Name, Color: c.Color}
		dictByID[c.ID] = entry
		dictOrder = append(dictOrder, entry)
	}
	seenIDs := map[string]bool{}
	for _, itemRaw := range dictionaryRaw {
		item, itemIsMap := asMap(itemRaw)
		id, idOk := strVal(item["id"])
		name, nameOk := strVal(item["name"])
		color, colorOk := strVal(item["color"])
		if !itemIsMap || !idOk || !dictIDPattern.MatchString(id) || seenIDs[id] ||
			!nameOk || strings.TrimSpace(name) == "" || utf16Len(name) > 160 ||
			!colorOk || !colorPatternFold.MatchString(color) {
			return nil, errors.New("Błędny słownik.")
		}
		seenIDs[id] = true
		if existing, exists := dictByID[id]; exists {
			if existing.Name != name {
				return nil, errors.New("Identyfikator klastra ma już inną nazwę.")
			}
			continue
		}
		entry := DictEntry{ID: id, Name: strings.TrimSpace(name), Color: color}
		dictByID[id] = entry
		dictOrder = append(dictOrder, entry)
	}

	entriesByID := map[string]Entry{}
	for _, e := range state.Entries {
		entriesByID[e.ID] = e
	}
	assignmentsByID := map[string]Assignment{}
	for _, a := range state.Collections.Classifications {
		assignmentsByID[a.ID] = a
	}

	result := &ReviewResult{
		Batch:      batch,
		Dictionary: dictOrder,
		Rows:       []ReviewRow{},
	}

	if batch.DictionaryOnly {
		changed := false
		for _, ref := range batch.Sources {
			entry, exists := entriesByID[ref.EntryID]
			if !exists || sourceHashForEntry(entry) != ref.SourceHash {
				changed = true
				break
			}
		}
		decidedSet := map[string]bool{}
		for _, id := range batch.Decided {
			decidedSet[id] = true
		}
		existingCluster := map[string]bool{}
		for _, c := range state.Collections.Clusters {
			existingCluster[c.ID] = true
		}
		candidates := []Candidate{}
		for _, itemRaw := range dictionaryRaw {
			item, _ := asMap(itemRaw)
			id, _ := strVal(item["id"])
			blocked := ""
			switch {
			case changed:
				blocked = "Źródła partii zmieniły się"
			case decidedSet[id] || existingCluster[id]:
				blocked = "Już rozpatrzono"
			}
			candidates = append(candidates, Candidate{Cluster: dictByID[id], Blocked: blocked})
		}
		result.Candidates = candidates
		return result, nil
	}

	rows := []ReviewRow{}
	for _, pRaw := range proposalsRaw {
		p, pIsMap := asMap(pRaw)
		entryID, _ := strVal(p["entryId"])
		sourceHash, _ := strVal(p["sourceHash"])
		quote, quoteOk := strVal(p["quote"])
		reason, reasonOk := strVal(p["reason"])
		kind, _ := strVal(p["kind"])
		clusterIDsRaw, clusterIDsOk := asSlice(p["clusterIds"])
		expectedHash, expectedOK := expected[entryID]
		valid := pIsMap && expectedOK && expectedHash == sourceHash &&
			quoteOk && reasonOk && inList(proposalKinds, kind) && clusterIDsOk
		clusterIDs := []string{}
		if valid {
			seenClusters := map[string]bool{}
			for _, cidRaw := range clusterIDsRaw {
				cid, isStr := strVal(cidRaw)
				if !isStr {
					valid = false
					break
				}
				if _, inDict := dictByID[cid]; !inDict {
					valid = false
					break
				}
				if seenClusters[cid] {
					valid = false
					break
				}
				seenClusters[cid] = true
				clusterIDs = append(clusterIDs, cid)
			}
		}
		if valid {
			switch kind {
			case "single":
				valid = len(clusterIDs) == 1
			case "mixed":
				valid = len(clusterIDs) >= 2
			case "unknown":
				valid = len(clusterIDs) == 0
			}
		}
		if !valid {
			return nil, errors.New("Niepoprawna propozycja lub powtórzony wpis.")
		}
		delete(expected, entryID)

		entry, entryFound := entriesByID[entryID]
		stale := !entryFound || sourceHashForEntry(entry) != sourceHash
		if !stale && (!strings.Contains(entry.Note, quote) ||
			(strings.TrimSpace(entry.Note) != "" && strings.TrimSpace(quote) == "")) {
			return nil, errors.New("Cytat nie występuje w oryginale.")
		}
		blocked := ""
		switch {
		case stale:
			blocked = "Zmienione lub usunięte źródło"
		case inList(batch.Decided, entryID):
			blocked = "Już rozpatrzono"
		default:
			if existing, exists := assignmentsByID[entryID]; exists && existing.Origin == "manual" {
				blocked = "Ręczne przypisanie"
			}
		}
		rows = append(rows, ReviewRow{
			EntryID: entryID,
			Entry:   entry,
			Found:   entryFound,
			Proposal: Proposal{
				EntryID:    entryID,
				SourceHash: sourceHash,
				Quote:      quote,
				Kind:       kind,
				Reason:     reason,
				ClusterIDs: clusterIDs,
			},
			Blocked: blocked,
		})
	}
	result.Rows = rows
	return result, nil
}
