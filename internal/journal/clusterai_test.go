package journal

import (
	"strings"
	"testing"
)

func aiFixtureState() State {
	obj := map[string]any{
		"schemaVersion": jsonNumber(3),
		"session":       nil,
		"current":       nil,
		"editor":        nil,
		"wake":          false,
		"filter":        "today",
		"lastBackupAt":  nil,
		"entries": []any{
			map[string]any{
				"id": "custom", "start": jsonNumber(1), "end": jsonNumber(2),
				"note": "test note", "tag": "", "blocked": false,
			},
		},
	}
	st, err := MigrateState(obj, fixedDeps(9100))
	if err != nil {
		panic(err)
	}
	return st
}

func aiFixture() (State, string, Batch, map[string]any) {
	state := aiFixtureState()
	requestJSON, batch, err := MakeRequest(state, 0, fixedDeps(9101))
	if err != nil {
		panic(err)
	}
	state.Collections.AI = []Batch{batch}
	reqObj := mustParseObjMap(requestJSON)
	records, _ := reqObj["records"].([]any)
	record, _ := records[0].(map[string]any)
	response := map[string]any{
		"format":     "cluster-proposal/v1",
		"batchId":    batch.ID,
		"dictionary": []any{map[string]any{"id": "test", "name": "Test", "color": "#366bcd"}},
		"proposals": []any{map[string]any{
			"entryId": record["entryId"], "sourceHash": record["sourceHash"],
			"quote": "note", "reason": "test", "clusterIds": []any{"test"}, "kind": "single",
		}},
	}
	return state, marshalStringNoEscape(response), batch, response
}

func mustParseObjMap(text string) map[string]any {
	v, err := decodeJSONAny(text)
	if err != nil {
		panic(err)
	}
	obj, _ := v.(map[string]any)
	return obj
}

func TestMakeRequestShape(t *testing.T) {
	state := aiFixtureState()
	requestJSON, batch, err := MakeRequest(state, 0, fixedDeps(9200))
	mustNoErr(t, err)
	req := mustParseObjMap(requestJSON)
	if req["format"] != "cluster-request/v1" {
		t.Errorf("format = %v", req["format"])
	}
	if req["batchId"] != batch.ID {
		t.Errorf("batchId mismatch")
	}
	if instruction, _ := strVal(req["instruction"]); !strings.Contains(instruction, "Zwróć jeden JSON") {
		t.Errorf("instruction = %q", instruction)
	}
	records, _ := req["records"].([]any)
	if len(records) != 1 {
		t.Fatalf("records = %v", records)
	}
	record, _ := records[0].(map[string]any)
	if record["note"] != "test note" {
		t.Errorf("record note = %v", record["note"])
	}
	hash, _ := strVal(record["sourceHash"])
	if len(hash) != 64 {
		t.Errorf("sourceHash len = %d", len(hash))
	}
	if batch.Status != "exported" || len(batch.Sources) != 1 || batch.RevisionID == "" {
		t.Errorf("batch = %+v", batch)
	}
	if _, _, err := MakeRequest(FreshState(fixedDeps(9201)), 0, fixedDeps(9202)); err == nil {
		t.Error("empty entries page must error")
	}
}

func TestClassifyReviewUndoManualProtection(t *testing.T) {
	state, text, batch, _ := aiFixture()
	deps := fixedDeps(9300)
	review, err := ReviewResponse(state, text)
	mustNoErr(t, err)
	if len(review.Rows) != 1 || review.Rows[0].Blocked != "" {
		t.Fatalf("rows = %+v", review.Rows)
	}
	collections, err := ApplyReview(state, review, map[string]string{"entry:custom": "accept"}, deps)
	mustNoErr(t, err)
	if len(collections.Classifications) != 1 {
		t.Fatalf("classifications = %d", len(collections.Classifications))
	}
	applied := collections.Classifications[0]
	if applied.EntryRevision != state.Entries[0].RevisionID {
		t.Errorf("entryRevision = %q, want %q", applied.EntryRevision, state.Entries[0].RevisionID)
	}
	if applied.Origin != "ai" || applied.Kind != "single" || len(applied.ClusterIDs) != 1 || applied.ClusterIDs[0] != "test" {
		t.Errorf("applied = %+v", applied)
	}
	if len(collections.Clusters) != 1 || collections.Clusters[0].ID != "test" {
		t.Errorf("clusters = %+v", collections.Clusters)
	}
	if collections.AI[0].ID != batch.ID || collections.AI[0].Status != "reviewed" {
		t.Errorf("batch after apply = %+v", collections.AI[0])
	}

	after := state
	after.Collections = collections
	review2, err := ReviewResponse(after, text)
	mustNoErr(t, err)
	if !strings.Contains(review2.Rows[0].Blocked, "rozpatrzono") {
		t.Errorf("re-review blocked = %q", review2.Rows[0].Blocked)
	}

	undone := UndoBatch(collections, collections.AI[0], deps)
	if len(undone.Classifications) != 1 || undone.Classifications[0].Kind != "unknown" {
		t.Errorf("undone = %+v", undone.Classifications)
	}
	if undone.AI[0].Status != "undone" {
		t.Errorf("batch status = %q", undone.AI[0].Status)
	}

	// A later manual revision (new revision id + manual origin) is protected.
	changed := ReviseAssignment(applied, 9999, "11111111-2222-4333-8444-555555555555", func(a *Assignment) {
		a.Origin = "manual"
	})
	protectedInput := collections
	protectedInput.Classifications = []Assignment{changed}
	protected := UndoBatch(protectedInput, collections.AI[0], deps)
	if len(protected.Classifications) != 1 || canonicalStringify(AssignmentToObj(protected.Classifications[0])) != canonicalStringify(AssignmentToObj(changed)) {
		t.Errorf("manual change not protected: %+v", protected.Classifications)
	}
	// Manual origin with the applied revision is protected as well.
	manualSameRev := applied
	manualSameRev.Origin = "manual"
	protected2 := UndoBatch(Collections{
		Clusters:        collections.Clusters,
		Classifications: []Assignment{manualSameRev},
		AI:              collections.AI,
	}, collections.AI[0], deps)
	if protected2.Classifications[0].Origin != "manual" || protected2.Classifications[0].Kind != "single" {
		t.Errorf("manual same-revision not protected: %+v", protected2.Classifications[0])
	}
}

func TestReviewValidationAndBlockedReasons(t *testing.T) {
	state, text, _, response := aiFixture()
	proposals, _ := response["proposals"].([]any)
	firstProp, _ := proposals[0].(map[string]any)

	patchProposal := func(patch map[string]any) string {
		obj := copyObj(response)
		prop := copyObj(firstProp)
		for k, v := range patch {
			prop[k] = v
		}
		obj["proposals"] = []any{prop}
		return marshalStringNoEscape(obj)
	}
	for name, patch := range map[string]map[string]any{
		"bad quote":   {"quote": "obcy cytat"},
		"bad hash":    {"sourceHash": "stary"},
		"bad cluster": {"clusterIds": []any{"missing"}},
	} {
		if _, err := ReviewResponse(state, patchProposal(patch)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	emptyObj := copyObj(response)
	emptyObj["proposals"] = []any{}
	if _, err := ReviewResponse(state, marshalStringNoEscape(emptyObj)); err == nil {
		t.Error("empty proposals must error (incomplete)")
	}

	// Manual assignment blocks acceptance.
	manualState := state
	manualState.Collections.Classifications = []Assignment{{
		ID: "custom", Origin: "manual", EntryRevision: "whatever", ClusterIDs: []string{},
		Kind: "unknown", RevisionID: "r-manual",
	}}
	review, err := ReviewResponse(manualState, text)
	mustNoErr(t, err)
	if !strings.Contains(review.Rows[0].Blocked, "Ręczne") {
		t.Errorf("manual blocked = %q", review.Rows[0].Blocked)
	}

	// Changed source.
	changedState := state
	changedState.Entries = append([]Entry{}, state.Entries...)
	changedState.Entries[0].Note = "zmiana"
	review, err = ReviewResponse(changedState, text)
	mustNoErr(t, err)
	if !strings.Contains(review.Rows[0].Blocked, "Zmienione") {
		t.Errorf("stale blocked = %q", review.Rows[0].Blocked)
	}

	// Removed source.
	removedState := state
	removedState.Entries = []Entry{}
	review, err = ReviewResponse(removedState, text)
	mustNoErr(t, err)
	if review.Rows[0].Found || !strings.Contains(review.Rows[0].Blocked, "usunięte") {
		t.Errorf("removed blocked = %q found=%v", review.Rows[0].Blocked, review.Rows[0].Found)
	}
}

func TestDecisionsImportFlow(t *testing.T) {
	state, text, _, _ := aiFixture()
	deps := fixedDeps(9400)
	review, err := ReviewResponse(state, text)
	mustNoErr(t, err)
	collections, err := ApplyReview(state, review, map[string]string{"custom": "accept"}, deps)
	mustNoErr(t, err)

	desktop := state
	desktop.Collections = collections
	// Commit once so the manifest matches the collections (as JS does via
	// commitGenerations mutating the passed object).
	commitKV := newMemKV()
	_, desktop, err = commitGenerationsDeps(commitKV, &state, desktop, nil, deps)
	mustNoErr(t, err)
	packet, err := DecodeBackup(EncodeDecisions(desktop, 100))
	mustNoErr(t, err)
	if !packet.DecisionsOnly {
		t.Fatal("packet should be decisions-only")
	}
	imported, err := ResolveImport(state, packet, ImportChoices{}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	if len(imported.Collections.Classifications) != 1 {
		t.Fatalf("classifications = %d", len(imported.Collections.Classifications))
	}
	if imported.Collections.Classifications[0].ID != collections.Classifications[0].ID {
		t.Error("classification id mismatch")
	}
	if len(imported.Entries) != 1 {
		t.Errorf("entries must be preserved: %d", len(imported.Entries))
	}

	// Foreign journal rejected.
	other := FreshState(fixedDeps(9401))
	other.JournalID = "00000000-0000-4000-8000-999999999999"
	if _, err := PlanImport(other, packet); err == nil || !strings.Contains(err.Error(), "innego") {
		t.Errorf("foreign decisions error = %v", err)
	}

	// Stale: entry edited after the proposal was made.
	staleState := state
	staleState.Entries = []Entry{ReviseEntry(state.Entries[0], "edited", "", false, 12345, "22222222-3333-4444-8555-666666666666")}
	plan, err := PlanImport(staleState, packet)
	mustNoErr(t, err)
	if len(plan.Stale) != 1 || plan.Stale[0] != "custom" {
		t.Errorf("stale = %v", plan.Stale)
	}

	// Conflict: local cluster with the same id but different content.
	local := state
	local.Collections = Collections{
		Clusters:        []Cluster{newTestCluster("test", deps)},
		Classifications: []Assignment{},
		AI:              state.Collections.AI,
	}
	// Ensure the local cluster name differs from the incoming one ("Test").
	local.Collections.Clusters[0].Name = "test"
	plan2, err := PlanImport(local, packet)
	mustNoErr(t, err)
	if len(plan2.CollectionConflicts) != 1 {
		t.Fatalf("collection conflicts = %d (%+v)", len(plan2.CollectionConflicts), plan2.CollectionConflicts)
	}
	conflict := plan2.CollectionConflicts[0]
	if _, err := ResolveImport(local, packet, ImportChoices{}, ImportMerge, 1, Deps{}); err == nil {
		t.Error("unresolved collection conflict must error")
	}
	resolved, err := ResolveImport(local, packet, ImportChoices{Collections: map[string]CollectionChoice{conflict.Key(): CollectionKeepLocal}}, ImportMerge, 1, Deps{})
	mustNoErr(t, err)
	if len(resolved.Collections.Clusters) != 1 || resolved.Collections.Clusters[0].Name != "test" {
		t.Errorf("resolved clusters = %+v", resolved.Collections.Clusters)
	}
}

func TestDictionaryOnlyMode(t *testing.T) {
	state := aiFixtureState()
	requestJSON, batch, err := MakeRequest(state, -1, fixedDeps(9500))
	mustNoErr(t, err)
	req := mustParseObjMap(requestJSON)
	if req["mode"] != "dictionary" {
		t.Errorf("mode = %v", req["mode"])
	}
	respTemplate, _ := req["response"].(map[string]any)
	if props, _ := respTemplate["proposals"].([]any); len(props) != 0 {
		t.Errorf("dictionary proposals template = %v", props)
	}
	state.Collections.AI = []Batch{batch}
	text := marshalStringNoEscape(map[string]any{
		"format":  "cluster-proposal/v1",
		"batchId": batch.ID,
		"dictionary": []any{
			map[string]any{"id": "x", "name": "X", "color": "#112233"},
			map[string]any{"id": "y", "name": "Y", "color": "#334455"},
		},
		"proposals": []any{},
	})
	review, err := ReviewResponse(state, text)
	mustNoErr(t, err)
	if len(review.Candidates) != 2 {
		t.Fatalf("candidates = %d", len(review.Candidates))
	}
	collections, err := ApplyReview(state, review, map[string]string{"cand:0": "accept", "cand:1": "reject"}, fixedDeps(9501))
	mustNoErr(t, err)
	if len(collections.Clusters) != 1 || collections.Clusters[0].ID != "x" {
		t.Errorf("clusters = %+v", collections.Clusters)
	}
	next := state
	next.Collections = collections
	kv := newMemKV()
	if _, next, err = commitGenerationsDeps(kv, &state, next, nil, fixedDeps(9502)); err != nil {
		t.Fatalf("commit after dictionary apply: %v", err)
	}
	packet, err := DecodeBackup(EncodeBackup(next, 100, []any{}))
	mustNoErr(t, err)
	if len(packet.Incoming.Collections.Clusters) != 1 || packet.Incoming.Collections.Clusters[0].ID != "x" {
		t.Errorf("backup clusters = %+v", packet.Incoming.Collections.Clusters)
	}
	request2, _, err := MakeRequest(next, 0, fixedDeps(9503))
	mustNoErr(t, err)
	req2 := mustParseObjMap(request2)
	dict, _ := req2["dictionary"].([]any)
	if len(dict) != 1 {
		t.Errorf("next request dictionary = %v", dict)
	}
}

func TestDayAxisDSTAndProfile(t *testing.T) {
	deps := fixedDeps(9600)
	state := FreshState(deps)
	hour := 3600000.0
	for day, hours := range map[string]float64{"2026-03-29": 23, "2026-10-25": 25} {
		axis, err := DaySegments(state, day, 0, nil)
		mustNoErr(t, err)
		if axis.End-axis.Start != hours*hour {
			t.Errorf("%s length = %v, want %v", day, axis.End-axis.Start, hours*hour)
		}
	}
	day := "2026-10-25"
	axis0, err := DaySegments(state, day, 0, nil)
	mustNoErr(t, err)
	start := axis0.Start
	state.Entries = []Entry{
		{ID: "a", Start: start - hour, End: start + 2*hour},
		{ID: "b", Start: start + hour, End: start + 3*hour},
	}
	state.Collections.Classifications = []Assignment{
		{ID: "a", Kind: "single", ClusterIDs: []string{"x"}},
		{ID: "b", Kind: "mixed", ClusterIDs: []string{"x", "y"}},
	}
	axis, err := DaySegments(state, day, start+4*hour, &Running{Start: start + 3*hour})
	mustNoErr(t, err)
	if axis.Covered != 4*hour {
		t.Errorf("covered = %v, want %v", axis.Covered, 4*hour)
	}
	kinds := []string{}
	for _, p := range axis.Parts {
		kinds = append(kinds, p.Kind)
	}
	if !idsEqual(kinds, []string{"cluster", "overlap", "mixed", "running", "gap"}) {
		t.Errorf("kinds = %v", kinds)
	}
	parent := "parent"
	state.Collections.Clusters = []Cluster{
		{ID: "x", ParentID: &parent},
		{ID: "y", ParentID: &parent},
		{ID: "parent"},
	}
	ms, ids := ClusterProfile(state, "parent")
	if ms != 2*hour {
		t.Errorf("profile ms = %v, want %v", ms, 2*hour)
	}
	if !idsEqual(ids, []string{"a", "b"}) {
		t.Errorf("profile ids = %v", ids)
	}
	clusterParts := []float64{}
	for _, p := range axis.Parts {
		if p.ClusterID != nil {
			clusterParts = append(clusterParts, p.To-p.From)
		}
	}
	if len(clusterParts) != 1 || clusterParts[0] != hour {
		t.Errorf("cluster parts = %v", clusterParts)
	}
}

func TestMixedSegmentsCountedOnce(t *testing.T) {
	deps := fixedDeps(9700)
	state := FreshState(deps)
	day := "2026-11-25"
	axis0, err := DaySegments(state, day, 0, nil)
	mustNoErr(t, err)
	start := axis0.Start
	minute := 60000.0
	at := func(m float64) float64 { return start + m*minute }
	state.Entries = []Entry{
		{ID: "one", Start: start, End: at(30), RevisionID: "r"},
		{ID: "two", Start: at(4), End: at(6)},
	}
	state.Collections.Clusters = []Cluster{newTestCluster("a", deps), newTestCluster("b", deps)}
	row := Assignment{
		ID: "one", Kind: "mixed", Origin: "manual", EntryRevision: "r",
		ClusterIDs: []string{"a", "b"},
		Segments: []Segment{
			{ClusterID: "a", From: start, To: at(10)},
			{ClusterID: "b", From: at(15), To: at(20)},
		},
		RevisionID: "row-r1",
	}
	state.Collections.Classifications = []Assignment{row}
	if err := ValidateCollections(state.Collections); err != nil {
		t.Fatalf("validate: %v", err)
	}
	if ms, _ := ClusterProfile(state, "a"); ms != 8*minute {
		t.Errorf("profile a = %v, want %v", ms, 8*minute)
	}
	if ms, _ := ClusterProfile(state, "b"); ms != 5*minute {
		t.Errorf("profile b = %v, want %v", ms, 5*minute)
	}
	axis, err := DaySegments(state, day, 0, nil)
	mustNoErr(t, err)
	if axis.Covered != 30*minute {
		t.Errorf("covered = %v, want %v", axis.Covered, 30*minute)
	}
	mixedTotal := 0.0
	for _, p := range axis.Parts {
		if p.Kind == "mixed" {
			mixedTotal += p.To - p.From
		}
	}
	if mixedTotal != 15*minute {
		t.Errorf("mixed total = %v, want %v", mixedTotal, 15*minute)
	}
	// Overlapping segments are rejected.
	bad := row
	bad.Segments = append(append([]Segment{}, row.Segments...), row.Segments[0])
	badState := state
	badState.Collections.Classifications = []Assignment{bad}
	if err := ValidateCollections(badState.Collections); err == nil {
		t.Error("overlapping segments must be rejected")
	}
	// Stale AI assignment does not count.
	stale := row
	stale.Origin = "ai"
	stale.EntryRevision = "before-edit"
	state.Collections.Classifications = []Assignment{stale}
	ms, ids := ClusterProfile(state, "a")
	if ms != 0 || len(ids) != 0 {
		t.Errorf("stale profile = %v %v, want 0 []", ms, ids)
	}
}

func TestCollectionsValidationErrors(t *testing.T) {
	cycle := Collections{Clusters: []Cluster{
		{ID: "a", RevisionID: "r", Name: "A", Color: "#112233", ParentID: strPtrCopy("b")},
		{ID: "b", RevisionID: "r", Name: "B", Color: "#112233", ParentID: strPtrCopy("a")},
	}}
	mustErrContains(t, ValidateCollections(cycle), "cykl")

	badColor := Collections{Clusters: []Cluster{
		{ID: "a", RevisionID: "r", Name: "A", Color: "red"},
	}}
	mustErrContains(t, ValidateCollections(badColor), "Błędny klaster")

	badAssign := Collections{Classifications: []Assignment{
		{ID: "e", RevisionID: "r", Kind: "single", ClusterIDs: []string{}, EntryRevision: "x", Origin: "ai"},
	}}
	mustErrContains(t, ValidateCollections(badAssign), "Błędne przypisanie")

	badBatch := Collections{AI: []Batch{
		{ID: "b", RevisionID: "r", Status: "pending", Decided: []string{}, Sources: []BatchSource{}},
	}}
	mustErrContains(t, ValidateCollections(badBatch), "Błędna partia")

	mustErrContains(t, ValidateManifest(nil), "Brak manifestu")
	badManifest := []ManifestItem{{Name: "clusters", Version: 1, Key: "dziennik-interwalow-data:ai:x"}}
	mustErrContains(t, ValidateManifest(badManifest), "Nieobsługiwana wersja lub klucz kolekcji")
}
