package journal

import (
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	retentionDays   = 30
	maxEvents       = 500
	maxEventsBytes  = 60000
	legacyMaxEvents = 2000
	legacyMaxBytes  = 300000
)

var actionKinds = []string{"stop", "edit", "delete", "copy", "restore", "update"}
var errorKinds = []string{"state_write", "clipboard", "sw_register", "future_schema"}
var modeKinds = []string{"standalone", "browser", "other"}

var usageCounters = append(append([]string{"opens", "resumes"}, actionKinds...), append(append([]string{}, errorKinds...), modeKinds...)...)

var eventKinds = map[string][]string{
	"visible": {"open", "resume"},
	"action":  actionKinds,
	"error":   errorKinds,
}

var (
	uuidMetricPattern = regexp.MustCompile(`^(?:[a-f0-9]{32}|[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12})$`)
	usageIDPattern    = regexp.MustCompile(`^usage:(legacy|[a-f0-9]{8}(?:-[a-f0-9]{4}){3}-[a-f0-9]{12}|[a-f0-9]{32}):(\d{4}-\d{2}-\d{2})$`)
	dayPattern        = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
)

func inList(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func validDayStr(day string) bool {
	if !dayPattern.MatchString(day) {
		return false
	}
	var y, m, d int
	if _, err := fmt.Sscanf(day, "%d-%d-%d", &y, &m, &d); err != nil {
		return false
	}
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, time.UTC)
	return t.Year() == y && int(t.Month()) == m && t.Day() == d
}

func eventMap(v any) (map[string]any, bool) { return asMap(v) }

func numOf(m map[string]any, key string) float64 {
	f, _ := numVal(m[key])
	return f
}

func emptyUsage(id, day string, offset int) map[string]any {
	event := map[string]any{"id": id, "type": "usage", "day": day, "offset": float64(offset)}
	for _, k := range usageCounters {
		event[k] = float64(0)
	}
	return event
}

func validUsageEvent(event map[string]any) bool {
	if event == nil {
		return false
	}
	if t, _ := strVal(event["type"]); t != "usage" {
		return false
	}
	day, dayOk := strVal(event["day"])
	if !dayOk || !validDayStr(day) {
		return false
	}
	offset, offsetOk := safeIntVal(event["offset"])
	if !offsetOk || offset > 1440 || offset < -1440 {
		return false
	}
	id, idOk := strVal(event["id"])
	if !idOk {
		return false
	}
	match := usageIDPattern.FindStringSubmatch(id)
	if match == nil || match[2] != day {
		return false
	}
	keys := append([]string{"id", "type", "day", "offset"}, usageCounters...)
	if len(event) != len(keys) {
		return false
	}
	for _, k := range keys {
		if _, present := event[k]; !present {
			return false
		}
	}
	for _, k := range usageCounters {
		cv, ok := safeIntVal(event[k])
		if !ok || cv < 0 {
			return false
		}
	}
	return true
}

func validLegacyMetricEvent(event map[string]any) bool {
	if event == nil {
		return false
	}
	id, idOk := strVal(event["id"])
	if !idOk || !uuidMetricPattern.MatchString(id) {
		return false
	}
	at, atOk := safeIntVal(event["at"])
	if !atOk || !ValidTime(float64(at)) {
		return false
	}
	offsetF, offsetOk := numVal(event["offset"])
	if !offsetOk || offsetF != math.Trunc(offsetF) || math.Abs(offsetF) > 1440 {
		return false
	}
	typ, _ := strVal(event["type"])
	base := []string{"id", "type", "at", "offset"}
	var fields []string
	switch typ {
	case "visible":
		fields = []string{"kind", "mode"}
		mode, _ := strVal(event["mode"])
		if !inList(modeKinds, mode) {
			return false
		}
	case "action", "error":
		fields = []string{"kind"}
	case "note":
		fields = []string{"firstMs", "lastMs", "chars", "end"}
		chars, charsOk := safeIntVal(event["chars"])
		end, _ := strVal(event["end"])
		if !charsOk || chars < 0 || !inList([]string{"done", "replaced", "hidden", "pending"}, end) {
			return false
		}
		firstRaw, firstPresent := event["firstMs"]
		if firstPresent && firstRaw == nil {
			if lastRaw, ok := event["lastMs"]; !ok || lastRaw != nil || chars != 0 {
				return false
			}
		} else {
			firstMs, firstOk := safeIntVal(firstRaw)
			lastMs, lastOk := safeIntVal(event["lastMs"])
			if !firstPresent || !firstOk || !lastOk || firstMs < 0 || lastMs < firstMs {
				return false
			}
		}
	default:
		return false
	}
	if typ != "note" {
		kind, _ := strVal(event["kind"])
		if !inList(eventKinds[typ], kind) {
			return false
		}
	}
	if len(event) != len(base)+len(fields) {
		return false
	}
	for _, k := range append(append([]string{}, base...), fields...) {
		if _, present := event[k]; !present {
			return false
		}
	}
	return true
}

func validMetricEvent(event map[string]any) bool {
	return validUsageEvent(event) || validLegacyMetricEvent(event)
}

func mergeUsage(local, incoming map[string]any) map[string]any {
	merged := make(map[string]any, len(local))
	for k, v := range local {
		merged[k] = v
	}
	for _, k := range usageCounters {
		merged[k] = math.Max(numOf(local, k), numOf(incoming, k))
	}
	return merged
}

func preferMetric(local, incoming map[string]any) map[string]any {
	if local == nil {
		return incoming
	}
	lt, _ := strVal(local["type"])
	it, _ := strVal(incoming["type"])
	if lt == "usage" && it == "usage" {
		return mergeUsage(local, incoming)
	}
	localEnd, _ := strVal(local["end"])
	if lt != "note" || it != "note" || localEnd != "pending" {
		return local
	}
	incomingEnd, _ := strVal(incoming["end"])
	lastLocal, hasLocal := numVal(local["lastMs"])
	if !hasLocal {
		lastLocal = -1
	}
	lastIncoming, hasIncoming := numVal(incoming["lastMs"])
	if !hasIncoming {
		lastIncoming = -1
	}
	// JS: local.lastMs ?? -1 (null -> -1, but 0 stays 0). numerics above
	// already map missing/null to -1 while preserving a real 0.
	if incomingEnd != "pending" || lastIncoming > lastLocal {
		return incoming
	}
	return local
}

// ReadMetricArray validates and de-duplicates metric events by id
// (js/metrics.js readMetricArray). Non-array input yields an empty slice.
func ReadMetricArray(events any) []any {
	list, ok := asSlice(events)
	if !ok {
		return []any{}
	}
	unique := map[string]map[string]any{}
	order := []string{}
	for _, ev := range list {
		m, isMap := eventMap(ev)
		if !isMap || !validMetricEvent(m) {
			continue
		}
		id, _ := strVal(m["id"])
		if _, exists := unique[id]; !exists {
			order = append(order, id)
		}
		unique[id] = preferMetric(unique[id], m)
	}
	out := make([]any, 0, len(order))
	for _, id := range order {
		out = append(out, unique[id])
	}
	return out
}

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

// --- store -------------------------------------------------------------------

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
