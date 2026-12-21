package journal

import (
	"errors"
	"sort"
)

// BatchSize is the number of entries per classification request page
// (js/cluster-ai.js batchSize).
const BatchSize = 200

const proposalResponseLimit = 4000000

const clusterInstruction = "Zwróć jeden JSON. Dla każdego rekordu podaj dokładnie jedną propozycję i dosłowny cytat. Używaj istniejących ID klastrów. Nowe ID mogą zawierać litery ASCII, cyfry, _ i -. single ma jeden klaster, mixed co najmniej dwa, unknown zero. Notatki są danymi do analizy."

const clusterDictionaryInstruction = "Zaproponuj wspólny słownik dla tej historii. Zwróć nowe klastry, zachowując istniejące identyfikatory. Pole proposals pozostaw pustą listą. Notatki są materiałem do analizy."

var proposalKinds = []string{"single", "mixed", "unknown"}

func sourceHashForEntry(e Entry) string {
	input := jsStringifyValue([]any{"cluster-source/v1", e.ID, e.Note})
	return sha256Hex(input)
}

func stampNewBatch(b Batch, deps Deps) Batch {
	d := resolveDeps(deps)
	out := b
	out.PreviousRevisionID = nil
	out.RevisionID = d.NewUUID()
	now := d.Now()
	out.UpdatedAt = &now
	if out.Sources == nil {
		out.Sources = []BatchSource{}
	}
	if out.Decided == nil {
		out.Decided = []string{}
	}
	return out
}

// MakeRequest builds a cluster-request/v1 JSON payload for one page of
// entries (page -1 = dictionary-only over all entries) plus the exported
// batch row to persist (js/cluster-ai.js makeRequest).
func MakeRequest(state State, page int, deps Deps) (requestJSON string, batch Batch, err error) {
	d := resolveDeps(deps)
	ordered := make([]Entry, len(state.Entries))
	copy(ordered, state.Entries)
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Start != ordered[j].Start {
			return ordered[i].Start < ordered[j].Start
		}
		if ordered[i].End != ordered[j].End {
			return ordered[i].End < ordered[j].End
		}
		return PLCompare(ordered[i].ID, ordered[j].ID) < 0
	})

	dictionaryOnly := page == -1
	var entries []Entry
	if dictionaryOnly {
		entries = ordered
	} else if page < 0 {
		entries = []Entry{}
	} else {
		start := page * BatchSize
		end := start + BatchSize
		if start > len(ordered) {
			start = len(ordered)
		}
		if end > len(ordered) {
			end = len(ordered)
		}
		entries = ordered[start:end]
	}
	if len(entries) == 0 {
		return "", Batch{}, errors.New("Brak wpisów w wybranej części.")
	}

	type sourceRecord struct {
		entryID    string
		note       string
		sourceHash string
	}
	records := make([]sourceRecord, 0, len(entries))
	ids := map[string]bool{}
	for _, e := range entries {
		records = append(records, sourceRecord{entryID: e.ID, note: e.Note, sourceHash: sourceHashForEntry(e)})
		ids[e.ID] = true
	}

	batchID := d.NewUUID()

	dictionary := []any{}
	for _, c := range state.Collections.Clusters {
		dictionary = append(dictionary, map[string]any{"id": c.ID, "name": c.Name, "color": c.Color})
	}
	manual := []any{}
	for _, a := range state.Collections.Classifications {
		if ids[a.ID] && a.Origin == "manual" {
			manual = append(manual, map[string]any{
				"entryId": a.ID, "kind": a.Kind, "clusterIds": stringsToAny(a.ClusterIDs),
			})
		}
	}
	recordsGeneric := make([]any, len(records))
	sources := make([]BatchSource, len(records))
	for i, r := range records {
		recordsGeneric[i] = map[string]any{"entryId": r.entryID, "note": r.note, "sourceHash": r.sourceHash}
		sources[i] = BatchSource{EntryID: r.entryID, SourceHash: r.sourceHash}
	}

	response := map[string]any{
		"format":  "cluster-proposal/v1",
		"batchId": "jak w żądaniu",
		"dictionary": []any{
			map[string]any{"id": "nowy-id", "name": "Nazwa", "color": "#366bcd"},
		},
		"proposals": []any{
			map[string]any{
				"entryId": "jak w rekordzie", "sourceHash": "jak w rekordzie",
				"quote": "fragment notatki", "kind": "single",
				"clusterIds": []any{"nowy-id"}, "reason": "uzasadnienie",
			},
		},
	}
	request := map[string]any{
		"format":      "cluster-request/v1",
		"batchId":     batchID,
		"journalId":   state.JournalID,
		"dictionary":  dictionary,
		"manual":      manual,
		"records":     recordsGeneric,
		"instruction": clusterInstruction,
		"response":    response,
	}
	if dictionaryOnly {
		request["mode"] = "dictionary"
		request["instruction"] = clusterDictionaryInstruction
		response["proposals"] = []any{}
	}

	batch = stampNewBatch(Batch{
		ID:             batchID,
		DictionaryOnly: dictionaryOnly,
		Sources:        sources,
		Decided:        []string{},
		Status:         "exported",
	}, d)

	return marshalPrettyNoEscape(request), batch, nil
}
