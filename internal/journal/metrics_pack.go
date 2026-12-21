package journal

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

// DayFromEvent returns the civil day (YYYY-MM-DD) of atMs shifted by
// offsetMin minutes east of UTC, or false when out of range
// (js/metrics.js dayFromEvent).
func DayFromEvent(atMs float64, offsetMin int) (string, bool) {
	shifted := atMs + float64(offsetMin)*60000
	if shifted < -8640000000000000 || shifted > 8640000000000000 || math.IsNaN(shifted) {
		return "", false
	}
	t := time.UnixMilli(int64(shifted)).UTC()
	year := t.Year()
	if year < 0 || year > 9999 {
		return "", false
	}
	return fmt.Sprintf("%04d-%02d-%02d", year, int(t.Month()), t.Day()), true
}

func dayFromEventObj(event map[string]any) (string, bool) {
	at, ok := numVal(event["at"])
	if !ok {
		at = 0
	}
	offsetF, _ := numVal(event["offset"])
	return DayFromEvent(at, int(offsetF))
}

// CutoffDay returns the first retained day: local civil date of now (per
// offsetAt) minus RETENTION_DAYS-1 days (js/metrics.js cutoffDay).
func CutoffDay(now float64, offsetAt func(atMs float64) int) string {
	offset := 0
	if offsetAt != nil {
		offset = offsetAt(now)
	}
	localDay, ok := DayFromEvent(now, offset)
	if !ok {
		// Fall through with UTC components.
		t := time.UnixMilli(int64(now + float64(offset)*60000)).UTC()
		localDay = fmt.Sprintf("%04d-%02d-%02d", t.Year(), int(t.Month()), t.Day())
	}
	var y, mo, d int
	fmt.Sscanf(localDay, "%d-%d-%d", &y, &mo, &d)
	cutoff := time.Date(y, time.Month(mo), d-(retentionDays-1), 0, 0, 0, 0, time.UTC)
	return fmt.Sprintf("%04d-%02d-%02d", cutoff.Year(), int(cutoff.Month()), cutoff.Day())
}

func compareEvents(a, b map[string]any) int {
	dayA := eventDayForCompare(a)
	dayB := eventDayForCompare(b)
	if dayA.day != dayB.day || dayA.ok != dayB.ok {
		// JS: null days compare greater than any string day via </>.
		if !dayA.ok && dayB.ok {
			return 1
		}
		if dayA.ok && !dayB.ok {
			return -1
		}
		if dayA.day < dayB.day {
			return -1
		}
		return 1
	}
	usageA := boolToInt(strValEq(a, "type", "usage"))
	usageB := boolToInt(strValEq(b, "type", "usage"))
	if usageA != usageB {
		return usageA - usageB
	}
	atA := numOf(a, "at")
	atB := numOf(b, "at")
	if atA != atB {
		if atA < atB {
			return -1
		}
		return 1
	}
	idA, _ := strVal(a["id"])
	idB, _ := strVal(b["id"])
	return PLCompare(idA, idB)
}

type eventDay struct {
	day string
	ok  bool
}

func eventDayForCompare(e map[string]any) eventDay {
	if t, _ := strVal(e["type"]); t == "usage" {
		day, _ := strVal(e["day"])
		return eventDay{day: day, ok: true}
	}
	day, ok := dayFromEventObj(e)
	return eventDay{day: day, ok: ok}
}

func strValEq(m map[string]any, key, want string) bool {
	v, _ := strVal(m[key])
	return v == want
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func utcOffsetAt(float64) int { return 0 }

// NormalizeEvents collapses legacy visible/action/error rows into daily
// usage counters, drops rows older than the 30-day retention cutoff, and
// sorts with compareEvents (js/metrics.js normalizeEvents). offsetAt maps
// an instant (ms) to minutes east of UTC; nil means UTC.
func NormalizeEvents(events []any, now float64, offsetAt func(atMs float64) int) []any {
	if offsetAt == nil {
		offsetAt = utcOffsetAt
	}
	cutoff := CutoffDay(now, offsetAt)
	usage := map[string]map[string]any{}
	usageOrder := []string{}
	rows := []map[string]any{}

	legacyUsage := func(event map[string]any, day string) map[string]any {
		id := "usage:legacy:" + day
		record, ok := usage[id]
		if !ok {
			offsetF, _ := numVal(event["offset"])
			record = emptyUsage(id, day, int(offsetF))
			usage[id] = record
			usageOrder = append(usageOrder, id)
		}
		return record
	}
	increment := func(record map[string]any, key string) {
		record[key] = numOf(record, key) + 1
	}

	for _, ev := range ReadMetricArray(events) {
		event, _ := asMap(ev)
		typ, _ := strVal(event["type"])
		if typ == "usage" {
			day, _ := strVal(event["day"])
			if day < cutoff {
				continue
			}
			id, _ := strVal(event["id"])
			base, exists := usage[id]
			if !exists {
				base = event
				usageOrder = append(usageOrder, id)
			}
			usage[id] = mergeUsage(base, event)
			continue
		}
		day, ok := dayFromEventObj(event)
		if !ok || day < cutoff {
			continue
		}
		kind, _ := strVal(event["kind"])
		switch typ {
		case "visible":
			record := legacyUsage(event, day)
			if kind == "open" {
				increment(record, "opens")
			} else {
				increment(record, "resumes")
			}
			mode, _ := strVal(event["mode"])
			increment(record, mode)
		case "action":
			increment(legacyUsage(event, day), kind)
		case "error":
			increment(legacyUsage(event, day), kind)
			rows = append(rows, event)
		case "note":
			rows = append(rows, event)
		}
	}
	for _, id := range usageOrder {
		rows = append(rows, usage[id])
	}
	sort.SliceStable(rows, func(i, j int) bool { return compareEvents(rows[i], rows[j]) < 0 })
	out := make([]any, len(rows))
	for i, r := range rows {
		out[i] = r
	}
	return out
}

// --- packing -----------------------------------------------------------------

type metricBatchItem struct {
	event    map[string]any
	imported bool
}

// MetricBatchItem is one exported batch entry for packing helpers.
type MetricBatchItem struct {
	Event    map[string]any
	Imported bool
}

func mergedBatch(batch []metricBatchItem, stored []any) ([]any, bool) {
	merged := map[string]map[string]any{}
	order := []string{}
	set := func(id string, m map[string]any) {
		if _, exists := merged[id]; !exists {
			order = append(order, id)
		}
		merged[id] = m
	}
	for _, ev := range ReadMetricArray(stored) {
		m, _ := asMap(ev)
		id, _ := strVal(m["id"])
		set(id, m)
	}
	hasImports := false
	for _, item := range batch {
		event := item.event
		id, _ := strVal(event["id"])
		local, exists := merged[id]
		var chosen map[string]any
		chosenIsEvent := false
		localEnd, _ := strVal(local["end"])
		localType, _ := strVal(local["type"])
		if !item.imported && exists && localType == "note" && localEnd == "pending" {
			chosen = event
			chosenIsEvent = true
		} else {
			chosen = preferMetric(local, event)
			// preferMetric returns the incoming map itself when it wins
			// (usage merges return a fresh map, which also counts as a
			// change in JS because the reference differs).
			chosenIsEvent = !exists || chosen != nil
			if exists {
				lt, _ := strVal(local["type"])
				it, _ := strVal(event["type"])
				if lt == "usage" && it == "usage" {
					chosenIsEvent = true
				} else {
					chosenIsEvent = sameEventPtr(chosen, event)
				}
			}
		}
		set(id, chosen)
		if item.imported && (!exists || chosenIsEvent) {
			hasImports = true
		}
	}
	out := make([]any, 0, len(order))
	for _, id := range order {
		out = append(out, merged[id])
	}
	return out, hasImports
}

func sameEventPtr(a, b map[string]any) bool {
	return fmt.Sprintf("%p", a) == fmt.Sprintf("%p", b)
}

type packedResult struct {
	events     []any
	serialized string
}

func serializePacked(events []any, maxEventsLimit, maxBytes int) ([]any, string) {
	bytesCount := 2
	parts := []string{}
	first := len(events)
	for first > 0 && len(parts) < maxEventsLimit {
		part := marshalStringNoEscape(events[first-1])
		nextSize := bytesCount + len(part)
		if len(parts) > 0 {
			nextSize++
		}
		if nextSize > maxBytes {
			break
		}
		parts = append(parts, part)
		bytesCount = nextSize
		first--
	}
	// reverse parts
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return events[first:], "[" + strings.Join(parts, ",") + "]"
}

// SerializePacked serializes events with the standard caps (500 / 60000
// bytes), keeping the newest events.
func SerializePacked(events []any) string {
	_, s := serializePacked(events, maxEvents, maxEventsBytes)
	return s
}

func packMetricsBatch(batch []metricBatchItem, stored []any, now float64, offsetAt func(float64) int) packedResult {
	events, _ := mergedBatch(batch, stored)
	packed, serialized := serializePacked(NormalizeEvents(events, now, offsetAt), maxEvents, maxEventsBytes)
	return packedResult{events: packed, serialized: serialized}
}

func packLegacyBatch(batch []metricBatchItem, stored []any) packedResult {
	events, hasImports := mergedBatch(batch, stored)
	if hasImports {
		sort.SliceStable(events, func(i, j int) bool {
			ai, _ := asMap(events[i])
			bi, _ := asMap(events[j])
			atA, atB := numOf(ai, "at"), numOf(bi, "at")
			if atA != atB {
				return atA < atB
			}
			idA, _ := strVal(ai["id"])
			idB, _ := strVal(bi["id"])
			return PLCompare(idA, idB) < 0
		})
	}
	packed, serialized := serializePacked(events, legacyMaxEvents, legacyMaxBytes)
	return packedResult{events: packed, serialized: serialized}
}

func batchFromEvents(events []any, imported bool) []metricBatchItem {
	batch := []metricBatchItem{}
	for _, ev := range events {
		if m, ok := asMap(ev); ok {
			batch = append(batch, metricBatchItem{event: m, imported: imported})
		}
	}
	return batch
}

// PackMetrics merges events into stored, normalizes with 30-day retention
// and caps at 500 events / 60000 bytes (UTC offset basis). Events are
// treated as a local (non-imported) batch.
func PackMetrics(events, stored []any, now float64) []any {
	return packMetricsBatch(batchFromEvents(events, false), stored, now, nil).events
}

// PackMetricsPacked is PackMetrics plus the serialized form.
func PackMetricsPacked(events, stored []any, now float64) ([]any, string) {
	r := packMetricsBatch(batchFromEvents(events, false), stored, now, nil)
	return r.events, r.serialized
}

// PackMetricsWithOffset is PackMetrics with an explicit offset function.
func PackMetricsWithOffset(events, stored []any, now float64, offsetAt func(float64) int) []any {
	return packMetricsBatch(batchFromEvents(events, false), stored, now, offsetAt).events
}

// PackLegacyMetrics merges events (treated as imported) into stored without
// normalizing, capped at 2000 events / 300000 bytes.
func PackLegacyMetrics(events, stored []any, now float64) []any {
	_ = now
	return packLegacyBatch(batchFromEvents(events, true), stored).events
}

// PackLegacyMetricsPacked is PackLegacyMetrics plus the serialized form.
func PackLegacyMetricsPacked(events, stored []any, now float64) ([]any, string) {
	_ = now
	r := packLegacyBatch(batchFromEvents(events, true), stored)
	return r.events, r.serialized
}
