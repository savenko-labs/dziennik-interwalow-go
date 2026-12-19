package journal

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
)

// canonical recompute in the test, mirroring the JS test helper (not the
// package implementation).
func testCanon(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case bool:
		if t {
			return "true"
		}
		return "false"
	case string:
		b, _ := json.Marshal(t)
		return string(b)
	case json.Number:
		f, _ := t.Float64()
		return jsNumberFormat(f)
	case float64:
		return jsNumberFormat(t)
	case []any:
		parts := []string{}
		for _, e := range t {
			parts = append(parts, testCanon(e))
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		parts := []string{}
		for _, k := range keys {
			kb, _ := json.Marshal(k)
			parts = append(parts, string(kb)+":"+testCanon(t[k]))
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func digestOf(v any) string {
	sum := sha256.Sum256([]byte(testCanon(v)))
	return hex.EncodeToString(sum[:])
}

func validV3Obj() map[string]any {
	return map[string]any{
		"schemaVersion": jsonNumber(3),
		"session":       nil,
		"current":       nil,
		"editor":        nil,
		"wake":          false,
		"filter":        "today",
		"lastBackupAt":  nil,
		"entries": []any{
			map[string]any{
				"id": "e1", "start": jsonNumber(10), "end": jsonNumber(20),
				"note": "pierwszy", "tag": "", "blocked": false,
			},
			map[string]any{
				"id": "e2", "start": jsonNumber(30), "end": jsonNumber(40),
				"note": "drugi", "tag": "gra", "blocked": false,
			},
		},
	}
}

var sampleEvent = map[string]any{
	"id": strings.Repeat("1", 32), "type": "action", "kind": "stop",
	"at": jsonNumber(100), "offset": jsonNumber(60),
}

func TestMigrationCopyMergesEvents(t *testing.T) {
	old := validV3Obj()
	embedded := copyObj(sampleEvent)
	embedded["id"] = strings.Repeat("2", 32)
	oldWithEvents := copyObj(old)
	oldWithEvents["events"] = []any{embedded, sampleEvent}
	raw := marshalStringNoEscape(oldWithEvents)
	kv := newMemKV(MainKey, raw, EventsKey, marshalStringNoEscape([]any{sampleEvent}))

	copyStr, err := MigrationCopy(kv, raw)
	mustNoErr(t, err)
	parsed, err := decodeJSONAny(copyStr)
	mustNoErr(t, err)
	copyObjParsed, _ := parsed.(map[string]any)
	events, _ := copyObjParsed["events"].([]any)
	if len(events) != 2 {
		t.Fatalf("checkpoint events = %v", events)
	}
	ids := []string{}
	for _, ev := range events {
		id, _ := strVal(asMapE(ev)["id"])
		ids = append(ids, id)
	}
	if !idsEqual(ids, []string{strings.Repeat("1", 32), strings.Repeat("2", 32)}) {
		t.Errorf("event order = %v", ids)
	}
	if got := kv.Get(MainKey); got == nil || *got != raw {
		t.Error("main record must be untouched by MigrationCopy")
	}
	if got := kv.Get(CheckpointKey); got == nil || *got != copyStr {
		t.Error("checkpoint must equal returned copy")
	}
}

func TestMigrationCopyFailureLeavesMainUntouched(t *testing.T) {
	old := validV3Obj()
	raw := marshalStringNoEscape(old)
	kv := newMemKV(MainKey, raw)
	kv.failSet = func(key, val string) error {
		if key == CheckpointKey {
			return fmt.Errorf("boom")
		}
		return nil
	}
	if _, err := MigrationCopy(kv, raw); err == nil {
		t.Fatal("expected checkpoint failure")
	}
	if got := kv.Get(MainKey); got == nil || *got != raw {
		t.Error("main changed on checkpoint failure")
	}
}

func TestDigestMatchesIndependentCanonical(t *testing.T) {
	old := validV3Obj()
	old["localTransfer"] = map[string]any{
		"receipts": []any{"accepted"},
		"deleted":  []any{"old-id"},
	}
	withoutLocal := copyObj(old)
	delete(withoutLocal, "localTransfer")
	withoutLocal["events"] = []any{sampleEvent}
	text := marshalStringNoEscape(withoutLocal)
	packet, err := DecodeBackup(text)
	mustNoErr(t, err)

	// Independent recomputation from the original object shape.
	canonInput := map[string]any{
		"incoming": testCanonObj(withoutLocal),
		"events":   []any{sampleEvent},
	}
	want := digestOf(canonInput)
	if packet.Digest != want {
		t.Errorf("digest = %s, want %s", packet.Digest, want)
	}
	// Repeated receipt suppresses the plan.
	st, err := MigrateState(withoutLocal, fixedDeps(41))
	mustNoErr(t, err)
	st.LocalTransfer = &LocalTransfer{Receipts: []string{want}}
	plan, err := PlanImport(st, packet)
	mustNoErr(t, err)
	if !plan.Repeated {
		t.Error("plan should be repeated")
	}
}

// testCanonObj strips the events key the way legacyState-in-digest does:
// v3 files with events: the digest incoming is legacyState(migrated),
// which has no events and entries in legacy shape. withoutLocal here
// already has legacy entries, so only events removal is needed.
func testCanonObj(withEvents map[string]any) map[string]any {
	out := copyObj(withEvents)
	delete(out, "events")
	return out
}

func TestGenerationsCommitHydrateRoundTrip(t *testing.T) {
	deps := fixedDeps(2000)
	kv := newMemKV()
	initial := FreshState(deps)
	next := initial
	next.Collections.Clusters = []Cluster{newTestCluster("c", deps)}
	next.LocalTransfer = &LocalTransfer{Deleted: []string{"removed"}}

	raw, updated, err := commitGenerationsDeps(kv, &initial, next, nil, deps)
	mustNoErr(t, err)
	if len(updated.Manifest) != 1 {
		t.Fatalf("manifest = %v", updated.Manifest)
	}
	rootParsed, err := decodeJSONAny(raw)
	mustNoErr(t, err)
	rootObj, _ := rootParsed.(map[string]any)
	rootState, err := StateFromGeneric(rootObj)
	mustNoErr(t, err)
	loaded, err := Hydrate(kv, rootState)
	mustNoErr(t, err)
	if len(loaded.Collections.Clusters) != 1 || loaded.Collections.Clusters[0].ID != "c" {
		t.Errorf("hydrated clusters = %+v", loaded.Collections.Clusters)
	}
	if loaded.LocalTransfer == nil || len(loaded.LocalTransfer.Deleted) != 1 {
		t.Errorf("loaded localTransfer = %+v", loaded.LocalTransfer)
	}

	// Recovery archive round-trip through DecodeBackup.
	archiveText := marshalStringNoEscape(CaptureRecovery(kv))
	packet, err := DecodeBackup(archiveText)
	mustNoErr(t, err)
	if len(packet.Incoming.Collections.Clusters) != 1 {
		t.Fatalf("recovery packet clusters = %d", len(packet.Incoming.Collections.Clusters))
	}
	restored, err := ResolveImport(FreshState(deps), packet, map[string]string{}, ResolveOpts{Desktop: true, At: 5})
	mustNoErr(t, err)
	if restored.JournalID != next.JournalID {
		t.Errorf("journal adoption failed: %q vs %q", restored.JournalID, next.JournalID)
	}
	if len(restored.Collections.Clusters) != 1 || restored.Collections.Clusters[0].ID != "c" {
		t.Errorf("restored clusters = %+v", restored.Collections.Clusters)
	}
	if restored.LocalTransfer == nil || len(restored.LocalTransfer.Deleted) != 1 {
		t.Errorf("restored deleted = %+v", restored.LocalTransfer)
	}

	// Failed root publish keeps the previous generation set.
	changed := loaded
	changed.Collections.Clusters = []Cluster{newTestCluster("other", deps)}
	sizeBefore := len(kv.m)
	kv.failSet = func(key, val string) error {
		if key == MainKey {
			return errQuota
		}
		return nil
	}
	if _, _, err := commitGenerationsDeps(kv, &loaded, changed, &raw, deps); err == nil {
		t.Fatal("expected root publish failure")
	}
	if len(kv.m) != sizeBefore {
		t.Errorf("keys after failed commit = %d, want %d (%v)", len(kv.m), sizeBefore, kv.Keys())
	}
	kv.failSet = nil
	mainRaw := kv.Get(MainKey)
	mainObjParsed, _ := decodeJSONAny(*mainRaw)
	mainState, _ := StateFromGeneric(mainObjParsed.(map[string]any))
	stillLoaded, err := Hydrate(kv, mainState)
	mustNoErr(t, err)
	if len(stillLoaded.Collections.Clusters) != 1 || stillLoaded.Collections.Clusters[0].ID != "c" {
		t.Errorf("previous generation lost: %+v", stillLoaded.Collections.Clusters)
	}

	// Stale expected raw is rejected before any write.
	if _, _, err := commitGenerationsDeps(kv, &loaded, changed, strPtrCopy("stale"), deps); err == nil {
		t.Error("stale expected must fail")
	}
	if len(kv.m) != sizeBefore {
		t.Error("stale commit wrote keys")
	}

	// Unchanged collections reuse the generation key.
	another := loaded
	another.Filter = "all"
	_, updated2, err := commitGenerationsDeps(kv, &loaded, another, &raw, deps)
	mustNoErr(t, err)
	if !reflect.DeepEqual(updated2.Manifest, loaded.Manifest) {
		t.Errorf("manifest should be reused: %v vs %v", updated2.Manifest, loaded.Manifest)
	}

	// Missing generation breaks hydration.
	for _, item := range loaded.Manifest {
		kv.Remove(item.Key)
	}
	if _, err := Hydrate(kv, rootState); err == nil {
		t.Error("hydrate with missing generation must fail")
	}
}

func TestSecondCollectionFailureCleansUp(t *testing.T) {
	deps := fixedDeps(3000)
	kv := newMemKV()
	initial := FreshState(deps)
	original := initial
	original.Collections.Clusters = []Cluster{newTestCluster("original", deps)}
	raw, _, err := commitGenerationsDeps(kv, &initial, original, nil, deps)
	mustNoErr(t, err)
	rootObjRaw, _ := decodeJSONAny(raw)
	rootState, _ := StateFromGeneric(rootObjRaw.(map[string]any))
	previous, err := Hydrate(kv, rootState)
	mustNoErr(t, err)

	next := previous
	next.Collections.Clusters = []Cluster{newTestCluster("new", deps)}
	next.Collections.AI = []Batch{{
		ID: "batch", RevisionID: "batch-r1", Status: "exported",
		Decided: []string{}, Sources: []BatchSource{},
	}}
	snapshot := kv.snapshot()
	kv.failSet = func(key, val string) error {
		if strings.HasPrefix(key, DataPrefix+"ai:") {
			return fmt.Errorf("quota")
		}
		return nil
	}
	if _, _, err := commitGenerationsDeps(kv, &previous, next, &raw, deps); err == nil {
		t.Fatal("expected ai generation failure")
	}
	if !reflect.DeepEqual(kv.snapshot(), snapshot) {
		t.Errorf("kv changed after failed commit:\n got %v\nwant %v", kv.snapshot(), snapshot)
	}
	kv.failSet = nil
	stillRaw := kv.Get(MainKey)
	stillObj, _ := decodeJSONAny(*stillRaw)
	stillState, _ := StateFromGeneric(stillObj.(map[string]any))
	stillLoaded, err := Hydrate(kv, stillState)
	mustNoErr(t, err)
	if len(stillLoaded.Collections.Clusters) != 1 || stillLoaded.Collections.Clusters[0].ID != "original" {
		t.Errorf("previous state changed: %+v", stillLoaded.Collections.Clusters)
	}
}

func TestCompetingTabChangeDetectedAtPublish(t *testing.T) {
	deps := fixedDeps(4000)
	kv := newMemKV()
	initial := FreshState(deps)
	original := initial
	original.Collections.Clusters = []Cluster{newTestCluster("original", deps)}
	raw, _, err := commitGenerationsDeps(kv, &initial, original, nil, deps)
	mustNoErr(t, err)
	rootObjRaw, _ := decodeJSONAny(raw)
	rootState, _ := StateFromGeneric(rootObjRaw.(map[string]any))
	previous, err := Hydrate(kv, rootState)
	mustNoErr(t, err)

	next := previous
	next.Collections.Clusters = []Cluster{newTestCluster("new", deps)}
	next.Collections.AI = []Batch{{
		ID: "batch", RevisionID: "batch-r1", Status: "exported",
		Decided: []string{}, Sources: []BatchSource{},
	}}
	snapshot := kv.snapshot()
	competingObj := copyObj(rootObjRaw.(map[string]any))
	competingObj["revision"] = "other-tab"
	competing := marshalStringNoEscape(competingObj)
	kv.onSetOK = func(m *memKV, key, val string) {
		if strings.HasPrefix(key, DataPrefix+"ai:") {
			m.m[MainKey] = competing
		}
	}
	_, _, err = commitGenerationsDeps(kv, &previous, next, &raw, deps)
	mustErrContains(t, err, "zmienił się")
	kv.onSetOK = nil
	want := snapshot
	want[MainKey] = competing
	if !reflect.DeepEqual(kv.snapshot(), want) {
		t.Errorf("kv after competing publish:\n got %v\nwant %v", kv.snapshot(), want)
	}
	// Retrying with the competing raw succeeds.
	saved, _, err := commitGenerationsDeps(kv, &previous, next, &competing, deps)
	mustNoErr(t, err)
	savedObj, _ := decodeJSONAny(saved)
	savedState, _ := StateFromGeneric(savedObj.(map[string]any))
	loaded, err := Hydrate(kv, savedState)
	mustNoErr(t, err)
	if len(loaded.Collections.AI) != 1 {
		t.Error("retry should publish ai generation")
	}
}

func TestStoreMigrationCheckpointAndRetry(t *testing.T) {
	embedded := copyObj(sampleEvent)
	embedded["id"] = strings.Repeat("2", 32)
	old := validV3Obj()
	old["events"] = []any{embedded}
	raw := marshalStringNoEscape(old)
	metricsPretty := marshalPrettyNoEscape([]any{sampleEvent})

	failKeys := []string{CheckpointKey, EventsKey, MainKey}
	for _, failKey := range failKeys {
		kv := newMemKV(MainKey, raw, EventsKey, metricsPretty)
		kv.failSet = func(key, val string) error {
			if key == failKey {
				return fmt.Errorf("boom")
			}
			return nil
		}
		store := &Store{KV: kv, Deps: fixedDeps(5000)}
		store.Load()
		if !store.NeedsMigration {
			t.Fatalf("%s: NeedsMigration should be true", failKey)
		}
		if store.Save(false) {
			t.Fatalf("%s: Save should fail", failKey)
		}
		if got := kv.Get(MainKey); got == nil || *got != raw {
			t.Errorf("%s: main record changed", failKey)
		}
		if got := kv.Get(EventsKey); got == nil || *got != metricsPretty {
			t.Errorf("%s: events key not restored: %v", failKey, got)
		}
		if !store.Broken {
			t.Errorf("%s: store should be broken after migration failure", failKey)
		}
		if store.Save(false) {
			t.Errorf("%s: second Save must stay blocked", failKey)
		}
		expectedCopy := copyObj(old)
		expectedCopy["events"] = []any{sampleEvent, embedded}
		checkpoint := kv.Get(CheckpointKey)
		if failKey == CheckpointKey {
			if checkpoint != nil {
				t.Errorf("%s: checkpoint should be absent", failKey)
			}
		} else {
			if checkpoint == nil {
				t.Fatalf("%s: checkpoint missing", failKey)
			}
			if got, want := canonicalStringify(mustParseObj(t, *checkpoint)), canonicalStringify(expectedCopy); got != want {
				t.Errorf("%s: checkpoint mismatch:\n got %s\nwant %s", failKey, got, want)
			}
		}
		for _, key := range kv.Keys() {
			if strings.HasPrefix(key, DataPrefix) {
				t.Errorf("%s: generation key leaked: %s", failKey, key)
			}
		}

		// Fresh store (module reload) retries successfully.
		kv.failSet = nil
		retry := &Store{KV: kv, Deps: fixedDeps(5001)}
		retry.Load()
		if !retry.NeedsMigration {
			t.Fatalf("%s: retry NeedsMigration should be true", failKey)
		}
		if !retry.Save(false) {
			t.Fatalf("%s: retry Save should succeed", failKey)
		}
		eventsRaw := kv.Get(EventsKey)
		parsedEvents, err := decodeJSONAny(*eventsRaw)
		mustNoErr(t, err)
		if got, want := canonicalStringify(parsedEvents), canonicalStringify(expectedCopy["events"]); got != want {
			t.Errorf("%s: events after retry = %s, want %s", failKey, got, want)
		}
		restarted := &Store{KV: kv, Deps: fixedDeps(5002)}
		restarted.Load()
		if restarted.NeedsMigration {
			t.Errorf("%s: restarted store should not need migration", failKey)
		}
		if len(restarted.State.Manifest) != 0 {
			t.Errorf("%s: manifest should be empty", failKey)
		}
		legacy := LegacyStateObj(GenericFromState(restarted.State))
		wantLegacy := copyObj(old)
		delete(wantLegacy, "events")
		if got, want := canonicalStringify(legacy), canonicalStringify(wantLegacy); got != want {
			t.Errorf("%s: legacy round-trip mismatch:\n got %s\nwant %s", failKey, got, want)
		}
	}
}

func mustParseObj(t *testing.T, text string) map[string]any {
	t.Helper()
	v, err := decodeJSONAny(text)
	mustNoErr(t, err)
	obj, _ := v.(map[string]any)
	return obj
}

func TestStoreQuotaRetryClearsEvents(t *testing.T) {
	deps := fixedDeps(6000)
	kv := newMemKV()
	initial := FreshState(deps)
	raw, _, err := commitGenerationsDeps(kv, &initial, initial, nil, deps)
	mustNoErr(t, err)
	kv.m[EventsKey] = `[{"id":"x"}]`

	rootFailuresLeft := 1
	kv.failSet = func(key, val string) error {
		if key == MainKey && rootFailuresLeft > 0 {
			rootFailuresLeft--
			return errQuota
		}
		return nil
	}
	metrics := NewMetricsStore(kv, deps, utcOffsetAt)
	store := &Store{KV: kv, Deps: deps, Metrics: metrics}
	store.Load()
	next := store.State
	next.Filter = "all"
	if !store.SaveState(next, false) {
		t.Fatal("quota retry should succeed")
	}
	if kv.Get(EventsKey) != nil {
		t.Error("events key should be cleared by quota retry")
	}
	if store.State.Filter != "all" {
		t.Errorf("filter = %q", store.State.Filter)
	}
	_ = raw
}

func TestStoreLoadAbsentAndFuture(t *testing.T) {
	kv := newMemKV()
	store := &Store{KV: kv, Deps: fixedDeps(7000)}
	store.Load()
	if store.Broken || store.NeedsMigration || store.LoadedRaw != nil {
		t.Error("absent main should load fresh cleanly")
	}

	futureKV := newMemKV(MainKey, `{"schemaVersion":9,"entries":[]}`)
	futureStore := &Store{KV: futureKV, Deps: fixedDeps(7001)}
	var shown []string
	futureStore.ShowError = func(msg string) { shown = append(shown, msg) }
	futureStore.Load()
	if !futureStore.Broken || futureStore.Future == nil {
		t.Fatal("future schema should block")
	}
	if futureStore.State.Filter != "all" {
		t.Errorf("future state filter = %q, want all", futureStore.State.Filter)
	}
	if len(shown) == 0 {
		t.Error("future load should show an error")
	}
	if futureStore.SaveState(futureStore.State, false) {
		t.Error("save must be blocked for future data")
	}
	// Reset save is also blocked while future data is present (JS checks
	// futureData after the newer check regardless of reset).
	if futureStore.SaveState(FreshState(fixedDeps(7002)), true) {
		t.Error("reset save must be blocked while future data present")
	}
}

func TestEffectiveVersionPrecedence(t *testing.T) {
	cases := []struct {
		obj  map[string]any
		want float64
	}{
		{map[string]any{"schemaVersion": jsonNumber(5)}, 5},
		{map[string]any{"version": jsonNumber(5)}, 5},
		{map[string]any{"schemaVersion": jsonNumber(4), "version": jsonNumber(9)}, 4},
		{map[string]any{"schemaVersion": jsonNumber(9), "version": jsonNumber(2)}, 9},
		{map[string]any{}, 0},
		{map[string]any{"schemaVersion": nil, "version": jsonNumber(3)}, 3},
	}
	for _, c := range cases {
		if got := effectiveSchemaVersion(c.obj); got != c.want {
			t.Errorf("effectiveSchemaVersion(%v) = %v, want %v", c.obj, got, c.want)
		}
	}
	if isFutureRecord(map[string]any{"schemaVersion": jsonNumber(4), "version": jsonNumber(9)}) {
		t.Error("schemaVersion must win over version alias")
	}
	if !isFutureRecord(map[string]any{"version": jsonNumber(5)}) {
		t.Error("version-only 5 must be future")
	}
}

func TestStoreVersionOnlyFutureBlocksReset(t *testing.T) {
	raw := `{"version":5,"entries":[]}`
	kv := newMemKV(MainKey, raw)
	deps := fixedDeps(7100)
	result := LoadState(kv, deps)
	if result.Future == nil {
		t.Fatal("version:5 record must load as Future, not merely Broken")
	}
	if !result.Broken {
		t.Error("future record should be broken/blocked")
	}

	store := &Store{KV: kv, Deps: deps}
	store.Load()
	if store.Future == nil {
		t.Fatal("store must hold Future for version:5 record")
	}
	if store.SaveState(FreshState(deps), true) {
		t.Fatal("reset save must be blocked for future data")
	}
	if got := kv.Get(MainKey); got == nil || *got != raw {
		t.Errorf("stored bytes changed by blocked reset: %v", got)
	}
	if store.SaveState(store.State, false) {
		t.Error("normal save must also be blocked")
	}
	if got := kv.Get(MainKey); got == nil || *got != raw {
		t.Errorf("stored bytes changed by blocked save: %v", got)
	}
}

func TestStoreVersion2AliasStillMigrates(t *testing.T) {
	obj := validV3Obj()
	delete(obj, "schemaVersion")
	obj["version"] = jsonNumber(2)
	raw := marshalStringNoEscape(obj)
	kv := newMemKV(MainKey, raw)
	deps := fixedDeps(7200)
	result := LoadState(kv, deps)
	if result.Future != nil {
		t.Fatal("version:2 alias must not be future")
	}
	if result.Broken {
		t.Fatal("version:2 record should load (migrate) cleanly")
	}
	if !result.NeedsMigrationSave {
		t.Error("version:2 record should need migration save")
	}
	if len(result.State.Entries) != 2 {
		t.Errorf("entries = %d, want 2", len(result.State.Entries))
	}
	if result.State.SchemaVersion != 4 {
		t.Errorf("migrated schema = %d, want 4", result.State.SchemaVersion)
	}
}

func TestStoreSchemaVersionWinsOverVersionAlias(t *testing.T) {
	obj := GenericFromState(FreshState(fixedDeps(7300)))
	obj["version"] = jsonNumber(9)
	raw := marshalStringNoEscape(obj)
	kv := newMemKV(MainKey, raw)
	result := LoadState(kv, fixedDeps(7301))
	if result.Future != nil {
		t.Fatal("schemaVersion:4 + version:9 must NOT be future (schemaVersion wins)")
	}
	if result.Broken {
		t.Fatal("valid v4 record with version alias should load cleanly")
	}
	if result.NeedsMigrationSave {
		t.Error("v4 record should not need migration save")
	}
}

func TestStoreStaleExpectedRejected(t *testing.T) {
	deps := fixedDeps(8000)
	kv := newMemKV()
	initial := FreshState(deps)
	if _, _, err := commitGenerationsDeps(kv, &initial, initial, nil, deps); err != nil {
		t.Fatal(err)
	}
	store := &Store{KV: kv, Deps: deps}
	store.Load()
	// Simulate another tab writing after our load.
	kv.m[MainKey] = `{"schemaVersion":4,"revision":"other"}`
	var shown []string
	store.ShowError = func(msg string) { shown = append(shown, msg) }
	next := store.State
	next.Filter = "all"
	if store.SaveState(next, false) {
		t.Fatal("save with stale loaded raw must fail")
	}
	found := false
	for _, msg := range shown {
		if strings.Contains(msg, "innej karcie") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected changed-tab message, got %v", shown)
	}
}
