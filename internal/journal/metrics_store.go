package journal

import (
	"fmt"
	"math"
	"time"
	"unicode/utf8"
)

// MetricsStore: queued metric events persisted to the events KV key.

type noteState struct {
	entryID string
	endedAt float64
	event   map[string]any
}

// MetricsStore buffers technical metrics in memory and flushes packed
// events to the EventsKey key (js/metrics.js module state). There is no
// background timer goroutine in Go: callers flush via Flush/Hide (deviation
// from the JS 800ms debounce timer).
type MetricsStore struct {
	kv             KV
	deps           Deps
	offsetAt       func(atMs float64) int
	pending        map[string]map[string]any
	pendingOrder   []string
	pendingImports []map[string]any
	note           *noteState
	suspended      bool
	wasVisible     bool
	hasBeenVisible bool
	fallbackDevice string
	deviceID       string
}

// NewMetricsStore creates a store. offsetAt returns minutes east of UTC at
// an instant (JS: -getTimezoneOffset()); nil means UTC.
func NewMetricsStore(kv KV, deps Deps, offsetAt func(atMs float64) int) *MetricsStore {
	if offsetAt == nil {
		offsetAt = utcOffsetAt
	}
	return &MetricsStore{
		kv:           kv,
		deps:         resolveDeps(deps),
		offsetAt:     offsetAt,
		pending:      map[string]map[string]any{},
		pendingOrder: []string{},
	}
}

// SetDeviceID sets the device id used in usage event ids. Invalid ids
// (not matching the JS UUID/hex patterns) are ignored in favour of the
// stored/fallback id.
func (s *MetricsStore) SetDeviceID(id string) { s.deviceID = id }

func (s *MetricsStore) localDeviceID() string {
	s.ensureInit()
	if s.deviceID != "" && uuidMetricPattern.MatchString(s.deviceID) {
		return s.deviceID
	}
	if saved := deviceIDFromKVRaw(s.kv); saved != "" {
		return saved
	}
	if s.fallbackDevice == "" {
		s.fallbackDevice = s.deps.NewHexID(32)
	}
	return s.fallbackDevice
}

func deviceIDFromKVRaw(kv KV) string {
	if kv == nil {
		return ""
	}
	raw := kv.Get(DeviceKey)
	if raw == nil {
		return ""
	}
	v, err := decodeJSONAny(*raw)
	if err != nil {
		return ""
	}
	m, ok := asMap(v)
	if !ok {
		return ""
	}
	id, _ := strVal(m["deviceId"])
	if uuidMetricPattern.MatchString(id) {
		return id
	}
	return ""
}

func (s *MetricsStore) newMetric(typ string, at float64) map[string]any {
	s.ensureInit()
	return map[string]any{
		"id":     s.deps.NewUUID(),
		"type":   typ,
		"at":     at,
		"offset": float64(s.offsetAt(at)),
	}
}

func (s *MetricsStore) storedMetrics() []any {
	if s.kv == nil {
		return []any{}
	}
	raw := s.kv.Get(EventsKey)
	if raw == nil {
		return []any{}
	}
	v, err := decodeJSONAny(*raw)
	if err != nil {
		return []any{}
	}
	return ReadMetricArray(v)
}

func (s *MetricsStore) storedMetricsFrom(kv KV) []any {
	if kv == nil {
		return []any{}
	}
	raw := kv.Get(EventsKey)
	if raw == nil {
		return []any{}
	}
	v, err := decodeJSONAny(*raw)
	if err != nil {
		return []any{}
	}
	return ReadMetricArray(v)
}

func (s *MetricsStore) ensureInit() {
	if s.pending == nil {
		s.pending = map[string]map[string]any{}
	}
	if s.pendingOrder == nil {
		s.pendingOrder = []string{}
	}
	if s.offsetAt == nil {
		s.offsetAt = utcOffsetAt
	}
	s.deps = resolveDeps(s.deps)
}

func (s *MetricsStore) queueMetric(event map[string]any) {
	s.ensureInit()
	if s.suspended {
		return
	}
	id, _ := strVal(event["id"])
	if _, exists := s.pending[id]; !exists {
		s.pendingOrder = append(s.pendingOrder, id)
	}
	s.pending[id] = event
	if len(s.pending) > maxEvents {
		oldest := s.pendingOrder[0]
		s.pendingOrder = s.pendingOrder[1:]
		delete(s.pending, oldest)
	}
}

func (s *MetricsStore) currentUsage(at float64) map[string]any {
	day, ok := DayFromEvent(at, s.offsetAt(at))
	if !ok {
		t := time.UnixMilli(int64(at + float64(s.offsetAt(at))*60000)).UTC()
		day = fmt.Sprintf("%04d-%02d-%02d", t.Year(), int(t.Month()), t.Day())
	}
	offset := s.offsetAt(at)
	id := "usage:" + s.localDeviceID() + ":" + day
	var base map[string]any
	if ev, exists := s.pending[id]; exists {
		base = ev
	}
	for _, ev := range s.pendingImports {
		evID, _ := strVal(ev["id"])
		if evID == id {
			if base != nil {
				base = mergeUsage(base, ev)
			} else {
				base = ev
			}
		}
	}
	if base == nil {
		for _, ev := range s.storedMetrics() {
			m, _ := asMap(ev)
			evID, _ := strVal(m["id"])
			if evID == id {
				if t, _ := strVal(m["type"]); t == "usage" {
					base = m
				}
				break
			}
		}
	}
	if base == nil || !validUsageEvent(base) {
		return emptyUsage(id, day, offset)
	}
	out := make(map[string]any, len(base))
	for k, v := range base {
		out[k] = v
	}
	out["day"] = day
	out["offset"] = float64(offset)
	return out
}

func (s *MetricsStore) updateUsage(patch map[string]float64, at float64) {
	s.ensureInit()
	if s.suspended {
		return
	}
	base := s.currentUsage(at)
	next := make(map[string]any, len(base))
	for k, v := range base {
		next[k] = v
	}
	for k, delta := range patch {
		next[k] = numOf(base, k) + delta
	}
	s.queueMetric(next)
}

// Suspend stops (or resumes) metric collection; suspending discards
// pending metrics (js suspendMetrics).
func (s *MetricsStore) Suspend(suspended bool) {
	s.suspended = suspended
	if suspended {
		s.DiscardPending()
	}
}

// DiscardPending drops buffered metrics without writing (JS
// discardPendingMetrics).
func (s *MetricsStore) DiscardPending() {
	s.pending = map[string]map[string]any{}
	s.pendingOrder = []string{}
	s.pendingImports = nil
	s.note = nil
}

// Clear discards pending metrics and removes the stored events key
// (JS clearMetrics).
func (s *MetricsStore) Clear() {
	s.DiscardPending()
	if s.kv != nil {
		s.kv.Remove(EventsKey)
	}
}

// RecordMetric mirrors recordMetric(type, kind).
func (s *MetricsStore) RecordMetric(typ, kind string) {
	at := s.deps.Now()
	if typ == "action" && inList(actionKinds, kind) {
		s.updateUsage(map[string]float64{kind: 1}, at)
		return
	}
	if typ == "error" && inList(errorKinds, kind) {
		s.updateUsage(map[string]float64{kind: 1}, at)
		event := s.newMetric("error", at)
		event["kind"] = kind
		s.queueMetric(event)
	}
}

// Record records one action/error kind, inferring the type from the kind
// lists (JS callers always pass both type and kind).
func (s *MetricsStore) Record(kind string) {
	if inList(actionKinds, kind) {
		s.RecordMetric("action", kind)
		return
	}
	if inList(errorKinds, kind) {
		s.RecordMetric("error", kind)
	}
}

// RecordError mirrors recordMetric('error', kind).
func (s *MetricsStore) RecordError(kind string) { s.RecordMetric("error", kind) }

func (s *MetricsStore) finishNote(end string) {
	if s.note == nil {
		return
	}
	event := make(map[string]any, len(s.note.event))
	for k, v := range s.note.event {
		event[k] = v
	}
	event["end"] = end
	s.note = nil
	s.queueMetric(event)
}

// BeginNote starts note-timing metrics for an entry edit session.
func (s *MetricsStore) BeginNote(entryID string, endedAtMs float64) {
	s.finishNote("replaced")
	event := s.newMetric("note", s.deps.Now())
	event["firstMs"] = nil
	event["lastMs"] = nil
	event["chars"] = float64(0)
	event["end"] = "pending"
	s.note = &noteState{entryID: entryID, endedAt: endedAtMs, event: event}
	s.queueMetric(event)
}

// UpdateNote records typing progress for the current note edit.
func (s *MetricsStore) UpdateNote(entryID, note string, inputAtMs float64) {
	if s.note == nil || s.note.entryID != entryID {
		return
	}
	elapsed := math.Round(inputAtMs - s.note.endedAt)
	event := make(map[string]any, len(s.note.event))
	for k, v := range s.note.event {
		event[k] = v
	}
	if event["firstMs"] == nil {
		event["firstMs"] = elapsed
	}
	event["lastMs"] = elapsed
	event["chars"] = float64(utf8.RuneCountInString(note))
	s.note.event = event
	s.queueMetric(event)
}

// FinishNote ends note-timing metrics with the given end kind.
func (s *MetricsStore) FinishNote(end string) { s.finishNote(end) }

func (s *MetricsStore) metricBatch() []metricBatchItem {
	batch := []metricBatchItem{}
	for _, id := range s.pendingOrder {
		if ev, ok := s.pending[id]; ok {
			batch = append(batch, metricBatchItem{event: ev, imported: false})
		}
	}
	for _, ev := range s.pendingImports {
		batch = append(batch, metricBatchItem{event: ev, imported: true})
	}
	return batch
}

func (s *MetricsStore) flushInto(kv KV) error {
	s.ensureInit()
	if kv == nil {
		return fmt.Errorf("metrics: nil KV")
	}
	if len(s.pending) == 0 && len(s.pendingImports) == 0 {
		return nil
	}
	batch := s.metricBatch()
	noteID := ""
	if s.note != nil {
		noteID, _ = strVal(s.note.event["id"])
	}
	s.pending = map[string]map[string]any{}
	s.pendingOrder = []string{}
	s.pendingImports = nil
	packed := packMetricsBatch(batch, s.storedMetricsFrom(kv), s.deps.Now(), s.offsetAt)
	if err := kv.Set(EventsKey, packed.serialized); err != nil {
		// JS clears pending before the write and only drops the note
		// state here; mirror that (the buffered batch is lost).
		for _, item := range batch {
			id, _ := strVal(item.event["id"])
			if noteID != "" && id == noteID {
				s.note = nil
			}
		}
		return err
	}
	return nil
}

// Flush writes buffered metrics to the store's KV (JS flushMetrics).
func (s *MetricsStore) Flush() { _ = s.flushInto(s.kv) }

// FlushIntoEvents writes buffered metrics into the given KV's events key.
func (s *MetricsStore) FlushIntoEvents(kv KV) error { return s.flushInto(kv) }

// Hide finishes any pending note as "hidden" and flushes (JS hideMetrics).
func (s *MetricsStore) Hide() {
	s.wasVisible = false
	s.finishNote("hidden")
	s.Flush()
}

// TrackVisibility mirrors trackVisibility with explicit inputs: mode is
// 'standalone' | 'browser' | 'other' when becoming visible.
func (s *MetricsStore) TrackVisibility(visible bool, mode string, now float64) {
	if visible == s.wasVisible {
		return
	}
	if !visible {
		s.Hide()
		return
	}
	patch := map[string]float64{}
	if s.hasBeenVisible {
		patch["resumes"] = 1
	} else {
		patch["opens"] = 1
	}
	if inList(modeKinds, mode) {
		patch[mode] = 1
	}
	s.updateUsage(patch, now)
	s.wasVisible = true
	s.hasBeenVisible = true
}

// QueueImported queues imported events for the next flush, collapsing them
// into pendingImports (JS queueImportedMetrics).
func (s *MetricsStore) QueueImported(events []any) {
	batch := batchFromEvents(events, true)
	// JS packs against the current pendingImports as the stored set.
	stored := make([]any, len(s.pendingImports))
	for i, ev := range s.pendingImports {
		stored[i] = ev
	}
	packed := packMetricsBatch(batch, stored, s.deps.Now(), s.offsetAt).events
	s.pendingImports = nil
	for _, ev := range packed {
		if m, ok := asMap(ev); ok {
			s.pendingImports = append(s.pendingImports, m)
		}
	}
}

// Snapshot returns the normalized packed events (pending + stored)
// (JS metricSnapshot).
func (s *MetricsStore) Snapshot() []any {
	return packMetricsBatch(s.metricBatch(), s.storedMetrics(), s.deps.Now(), s.offsetAt).events
}

// RawSnapshot returns stored events packed without normalization
// (JS rawMetricSnapshot).
func (s *MetricsStore) RawSnapshot() []any {
	return packLegacyBatch(nil, s.storedMetrics()).events
}

// LocalStorageEventMatchesRemoval reports whether the events key is absent
// (JS localStorageEventMatchesRemoval).
func (s *MetricsStore) LocalStorageEventMatchesRemoval() bool {
	if s.kv == nil {
		return false
	}
	return s.kv.Get(EventsKey) == nil
}
