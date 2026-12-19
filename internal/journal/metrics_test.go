package journal

import (
	"fmt"
	"testing"
)

var metricCounters = []string{
	"opens", "resumes", "stop", "edit", "delete", "copy", "restore", "update",
	"state_write", "clipboard", "sw_register", "future_schema", "standalone", "browser", "other",
}

func metricID(n int) string { return fmt.Sprintf("%032x", n) }

const testDeviceID = "aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa"
const metricsNow = 1797412800000 // 2026-12-16T12:00:00Z approx (computed in test via parseMS)

func usageEvent(day string, offset int, extra map[string]float64) map[string]any {
	ev := map[string]any{
		"id": "usage:" + testDeviceID + ":" + day, "type": "usage",
		"day": day, "offset": float64(offset),
	}
	for _, k := range metricCounters {
		ev[k] = float64(0)
	}
	for k, v := range extra {
		ev[k] = v
	}
	return ev
}

func metricTypeList(events []any) []string {
	types := []string{}
	for _, ev := range events {
		m, _ := asMap(ev)
		t, _ := strVal(m["type"])
		types = append(types, t)
	}
	return types
}

func findUsage(events []any) map[string]any {
	for _, ev := range events {
		m, _ := asMap(ev)
		if t, _ := strVal(m["type"]); t == "usage" {
			return m
		}
	}
	return nil
}

func TestMetricsCollapseLegacy(t *testing.T) {
	now := parseMS("2026-12-16T12:00:00Z")
	at := parseMS("2026-12-16T10:00:00Z")
	events := []any{
		map[string]any{"id": metricID(1), "type": "visible", "kind": "open", "mode": "standalone", "at": at, "offset": float64(0)},
		map[string]any{"id": metricID(2), "type": "visible", "kind": "resume", "mode": "standalone", "at": at + 1000, "offset": float64(0)},
		map[string]any{"id": metricID(3), "type": "action", "kind": "stop", "at": at + 2000, "offset": float64(0)},
		map[string]any{"id": metricID(4), "type": "action", "kind": "delete", "at": parseMS("2026-10-01T10:00:00Z"), "offset": float64(0)},
		map[string]any{"id": metricID(5), "type": "error", "kind": "clipboard", "at": at + 3000, "offset": float64(0)},
		map[string]any{"id": metricID(6), "type": "note", "at": at + 4000, "offset": float64(0), "firstMs": float64(1000), "lastMs": float64(5000), "chars": float64(5), "end": "done"},
	}
	records := PackMetrics([]any{}, events, now)
	for _, typ := range metricTypeList(records) {
		if typ == "visible" || typ == "action" {
			t.Fatalf("legacy %s survived collapse: %v", typ, records)
		}
	}
	dayUsage := findUsage(records)
	if dayUsage == nil {
		t.Fatal("no usage record")
	}
	if dayUsage["id"] != "usage:legacy:2026-12-16" {
		t.Errorf("usage id = %v", dayUsage["id"])
	}
	checks := map[string]float64{"opens": 1, "resumes": 1, "standalone": 2, "stop": 1, "delete": 0, "clipboard": 1}
	for key, want := range checks {
		if got := numOf(dayUsage, key); got != want {
			t.Errorf("%s = %v, want %v", key, got, want)
		}
	}
	errorCount, noteCount := 0, 0
	for _, typ := range metricTypeList(records) {
		switch typ {
		case "error":
			errorCount++
		case "note":
			noteCount++
		}
	}
	if errorCount != 1 || noteCount != 1 {
		t.Errorf("errors=%d notes=%d", errorCount, noteCount)
	}
}

func TestMetricsUsageMergesMax(t *testing.T) {
	now := parseMS("2026-12-16T12:00:00Z")
	local := usageEvent("2026-12-15", 60, map[string]float64{"opens": 5, "stop": 1})
	incoming := usageEvent("2026-12-15", 60, map[string]float64{"opens": 3, "stop": 4})
	duplicated := ReadMetricArray([]any{local, incoming})
	if len(duplicated) != 1 {
		t.Fatalf("dedup len = %d", len(duplicated))
	}
	first, _ := asMap(duplicated[0])
	if numOf(first, "opens") != 5 || numOf(first, "stop") != 4 {
		t.Errorf("merged opens=%v stop=%v", first["opens"], first["stop"])
	}
	packed := PackMetrics([]any{incoming}, []any{local}, now)
	record := findUsage(packed)
	if record == nil {
		t.Fatal("no usage in packed")
	}
	if numOf(record, "opens") != 5 || numOf(record, "stop") != 4 {
		t.Errorf("packed opens=%v stop=%v", record["opens"], record["stop"])
	}
}

func TestMetricsRetentionAndCaps(t *testing.T) {
	now := parseMS("2026-12-16T12:00:00Z")
	kept := map[string]any{"id": metricID(1), "type": "note", "at": parseMS("2026-11-17T12:00:00Z"), "offset": float64(0), "firstMs": float64(1), "lastMs": float64(2), "chars": float64(3), "end": "done"}
	expired := map[string]any{"id": metricID(2), "type": "note", "at": parseMS("2026-11-16T12:00:00Z"), "offset": float64(0), "firstMs": float64(1), "lastMs": float64(2), "chars": float64(3), "end": "done"}
	packed := PackMetrics([]any{}, []any{kept, expired}, now)
	if len(packed) != 1 {
		t.Fatalf("packed = %v", packed)
	}
	if id, _ := strVal(asMapE(packed[0])["id"]); id != metricID(1) {
		t.Errorf("kept id = %q", id)
	}
	if got := PackMetrics([]any{}, []any{expired}, now); len(got) != 0 {
		t.Errorf("expired only = %v", got)
	}

	notes := []any{}
	for i := 0; i < 600; i++ {
		notes = append(notes, map[string]any{
			"id": metricID(i + 1), "type": "note", "at": now - float64(i*1000),
			"offset": float64(0), "firstMs": float64(1), "lastMs": float64(2),
			"chars": float64(3), "end": "done",
		})
	}
	bounded, serialized := PackMetricsPacked([]any{}, notes, now)
	if len(bounded) > 500 {
		t.Errorf("bounded len = %d > 500", len(bounded))
	}
	if len(serialized) > 60000 {
		t.Errorf("serialized len = %d > 60000", len(serialized))
	}
	keptIDs := map[string]bool{}
	for _, ev := range bounded {
		id, _ := strVal(asMapE(ev)["id"])
		keptIDs[id] = true
	}
	if !keptIDs[metricID(1)] {
		t.Error("newest note id1 must be kept")
	}
	if keptIDs[metricID(600)] {
		t.Error("oldest note id600 must be dropped by caps")
	}
}

func asMapE(v any) map[string]any {
	m, _ := asMap(v)
	return m
}

func TestMetricsCutoffAndDayFromEvent(t *testing.T) {
	now := parseMS("2026-12-16T12:00:00Z")
	if got := CutoffDay(now, utcOffsetAt); got != "2026-11-17" {
		t.Errorf("cutoff = %q, want 2026-11-17", got)
	}
	// +60 offset pushes 2026-12-16T23:30Z into Dec 17 local.
	ts := parseMS("2026-12-16T23:30:00Z")
	day, ok := DayFromEvent(ts, 60)
	if !ok || day != "2026-12-17" {
		t.Errorf("day = %q ok=%v", day, ok)
	}
	if _, ok := DayFromEvent(ts, 0); !ok {
		t.Error("day should be ok")
	}
}

func TestMetricsStoreActionGoesToUsage(t *testing.T) {
	now := parseMS("2026-12-16T12:00:00Z")
	kv := newMemKV(DeviceKey, `{"deviceId":"`+testDeviceID+`","role":"phone"}`)
	store := NewMetricsStore(kv, fixedDeps(now), utcOffsetAt)
	store.Record("edit")
	store.Record("edit")
	store.RecordError("clipboard")
	store.Hide()

	raw := kv.Get(EventsKey)
	if raw == nil {
		t.Fatal("events key missing after Hide")
	}
	parsed, err := decodeJSONAny(*raw)
	mustNoErr(t, err)
	saved, _ := parsed.([]any)
	dayUsage := findUsage(saved)
	if dayUsage == nil {
		t.Fatal("no usage saved")
	}
	wantID := "usage:" + testDeviceID + ":2026-12-16"
	if dayUsage["id"] != wantID {
		t.Errorf("usage id = %v, want %s", dayUsage["id"], wantID)
	}
	if numOf(dayUsage, "edit") != 2 || numOf(dayUsage, "clipboard") != 1 {
		t.Errorf("edit=%v clipboard=%v", dayUsage["edit"], dayUsage["clipboard"])
	}
	for _, typ := range metricTypeList(saved) {
		if typ == "action" {
			t.Error("action events must collapse into usage")
		}
	}
	errorCount := 0
	for _, typ := range metricTypeList(saved) {
		if typ == "error" {
			errorCount++
		}
	}
	if errorCount != 1 {
		t.Errorf("error events = %d, want 1", errorCount)
	}
	for _, typ := range metricTypeList(store.Snapshot()) {
		if typ == "action" {
			t.Error("snapshot contains action")
		}
	}
}

func TestMetricsStoreImportedLegacyCollapsesOnFlush(t *testing.T) {
	now := parseMS("2026-12-16T12:00:00Z")
	kv := newMemKV(DeviceKey, `{"deviceId":"`+testDeviceID+`","role":"phone"}`)
	store := NewMetricsStore(kv, fixedDeps(now), utcOffsetAt)
	store.QueueImported([]any{
		map[string]any{"id": metricID(1), "type": "visible", "kind": "open", "mode": "standalone", "at": now, "offset": float64(0)},
		map[string]any{"id": metricID(2), "type": "action", "kind": "copy", "at": now, "offset": float64(0)},
	})
	store.Hide()
	raw := kv.Get(EventsKey)
	if raw == nil {
		t.Fatal("events missing")
	}
	parsed, err := decodeJSONAny(*raw)
	mustNoErr(t, err)
	saved, _ := parsed.([]any)
	for _, typ := range metricTypeList(saved) {
		if typ == "visible" || typ == "action" {
			t.Fatalf("%s survived import collapse", typ)
		}
	}
	dayUsage := findUsage(saved)
	if dayUsage == nil {
		t.Fatal("no usage")
	}
	if dayUsage["id"] != "usage:legacy:2026-12-16" {
		t.Errorf("usage id = %v", dayUsage["id"])
	}
	if numOf(dayUsage, "opens") != 1 || numOf(dayUsage, "standalone") != 1 || numOf(dayUsage, "copy") != 1 {
		t.Errorf("usage = %v", dayUsage)
	}
}

func TestMetricsStoreSuspendAndClear(t *testing.T) {
	now := parseMS("2026-12-16T12:00:00Z")
	kv := newMemKV()
	store := NewMetricsStore(kv, fixedDeps(now), utcOffsetAt)
	store.Record("edit")
	store.Suspend(true)
	if got := store.Snapshot(); len(got) != 0 {
		t.Errorf("suspended snapshot = %v", got)
	}
	store.Record("edit") // suspended: ignored
	store.Suspend(false)
	store.Record("stop")
	store.Hide()
	if kv.Get(EventsKey) == nil {
		t.Fatal("events expected after resume")
	}
	store.Clear()
	if kv.Get(EventsKey) != nil {
		t.Error("Clear must remove events key")
	}
}

func TestMetricsNoteLifecycle(t *testing.T) {
	now := parseMS("2026-12-16T12:00:00Z")
	kv := newMemKV()
	store := NewMetricsStore(kv, fixedDeps(now), utcOffsetAt)
	store.BeginNote("entry-1", 1000)
	store.UpdateNote("entry-1", "hello", 2500)
	store.UpdateNote("other", "ignored", 3000)
	store.FinishNote("done")
	store.Hide()
	raw := kv.Get(EventsKey)
	if raw == nil {
		t.Fatal("events missing")
	}
	parsed, err := decodeJSONAny(*raw)
	mustNoErr(t, err)
	saved, _ := parsed.([]any)
	found := false
	for _, ev := range saved {
		m := asMapE(ev)
		if typ, _ := strVal(m["type"]); typ == "note" {
			found = true
			if m["end"] != "done" {
				t.Errorf("note end = %v", m["end"])
			}
			if numOf(m, "chars") != 5 {
				t.Errorf("chars = %v", m["chars"])
			}
			if numOf(m, "firstMs") != 1500 || numOf(m, "lastMs") != 1500 {
				t.Errorf("first/last = %v/%v", m["firstMs"], m["lastMs"])
			}
		}
	}
	if !found {
		t.Error("note event missing")
	}
}
