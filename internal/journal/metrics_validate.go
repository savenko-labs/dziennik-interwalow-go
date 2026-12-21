package journal

import (
	"fmt"
	"math"
	"regexp"
	"time"
)

// Metrics event validation and merging (pure, storage-free).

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
