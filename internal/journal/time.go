package journal

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"time"

	_ "time/tzdata"
)

// ValidTime mirrors validTime in js/time.js: finite and within JS Date range.
func ValidTime(f float64) bool {
	return !math.IsNaN(f) && !math.IsInf(f, 0) && f >= 0 && f <= 8640000000000000
}

// Pad2 mirrors pad() from js/time.js.
func Pad2(n int) string { return fmt.Sprintf("%02d", n) }

func locOrUTC(loc *time.Location) *time.Location {
	if loc == nil {
		return time.UTC
	}
	return loc
}

// msTime converts a JS millisecond timestamp to time.Time. int64(f)
// truncates toward zero like JS Date construction for the values that pass
// ValidTime (non-negative).
func msTime(ts float64, loc *time.Location) time.Time {
	return time.UnixMilli(int64(ts)).In(locOrUTC(loc))
}

// FormatDate formats ts as YYYY-MM-DD in loc.
func FormatDate(ts float64, loc *time.Location) string {
	return msTime(ts, loc).Format("2006-01-02")
}

// FormatTime formats ts as HH:MM:SS in loc.
func FormatTime(ts float64, loc *time.Location) string {
	return msTime(ts, loc).Format("15:04:05")
}

// FormatDuration mirrors duration() in js/time.js.
func FormatDuration(ms float64) string {
	s := math.Max(0, math.Floor(ms/1000))
	m := math.Floor(s / 60)
	if m < 60 {
		return fmt.Sprintf("%02d:%02d", int(m), int(math.Mod(s, 60)))
	}
	return fmt.Sprintf("%d:%02d:%02d", int(m/60), int(math.Mod(m, 60)), int(math.Mod(s, 60)))
}

// MidnightMS returns local midnight of the day containing ts, shifted by
// offsetDays civil days (js midnight()).
func MidnightMS(ts float64, loc *time.Location, offsetDays int) float64 {
	l := locOrUTC(loc)
	t := msTime(ts, l)
	return float64(time.Date(t.Year(), t.Month(), t.Day()+offsetDays, 0, 0, 0, 0, l).UnixMilli())
}

// DayPart is one entry slice inside a day group (js groupDays part).
// For a running part, Entry carries only Start (the running {start} object).
type DayPart struct {
	Entry   Entry
	Start   float64
	Stop    float64
	End     float64
	Running bool
	Live    bool
}

// DayGroup is one calendar day of grouped entries.
type DayGroup struct {
	Key   float64
	Total float64
	Parts []DayPart
}

// GroupDays transliterates groupDays() from js/time.js.
func GroupDays(entries []Entry, current *Running, now float64, loc *time.Location) []DayGroup {
	l := locOrUTC(loc)
	days := map[float64]*DayGroup{}
	order := []float64{}

	split := func(entry Entry, running bool) {
		start0 := entry.Start
		end := entry.End
		if running {
			end = math.Max(start0, now)
		}
		start := start0
		var boundary float64
		for {
			key := MidnightMS(start, l, 0)
			boundary = MidnightMS(start, l, 1)
			stop := end
			if !math.IsInf(boundary, 0) && !math.IsNaN(boundary) {
				stop = math.Min(end, boundary)
			}
			day, ok := days[key]
			if !ok {
				day = &DayGroup{Key: key, Parts: []DayPart{}}
				days[key] = day
				order = append(order, key)
			}
			part := DayPart{
				Entry:   entry,
				Start:   start,
				Stop:    stop,
				End:     end,
				Running: running,
				Live:    running && stop != boundary,
			}
			day.Total += stop - start
			day.Parts = append(day.Parts, part)
			start = stop
			if !(start < end || (running && start == boundary)) {
				break
			}
		}
	}

	for _, e := range entries {
		split(e, false)
	}
	if current != nil {
		split(Entry{Start: current.Start}, true)
	}

	out := make([]DayGroup, 0, len(order))
	for _, k := range order {
		out = append(out, *days[k])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Key > out[j].Key })
	return out
}

// --- Polish labels (js/presentation.js dayFormat, pl-PL) ---------------------

var monthShortPL = []string{"sty", "lut", "mar", "kwi", "maj", "cze", "lip", "sie", "wrz", "paź", "lis", "gru"}

// WeekdayShortPL indexed by time.Weekday (Sunday=0).
var weekdayShortPL = []string{"niedz.", "pon.", "wt.", "śr.", "czw.", "pt.", "sob."}

// FormatDayLabel formats like Intl pl-PL {weekday:'short',day:'numeric',
// month:'short',year:'numeric'}: "niedz., 29 mar 2026".
func FormatDayLabel(ts float64, loc *time.Location) string {
	t := msTime(ts, loc)
	return fmt.Sprintf("%s, %d %s %d", weekdayShortPL[int(t.Weekday())], t.Day(), monthShortPL[int(t.Month())-1], t.Year())
}

// FormatDateTimePL formats like pl-PL date+time: "29.03.2026, 12:34:56".
func FormatDateTimePL(ts float64, loc *time.Location) string {
	t := msTime(ts, loc)
	return fmt.Sprintf("%02d.%02d.%04d, %02d:%02d:%02d",
		t.Day(), int(t.Month()), t.Year(), t.Hour(), t.Minute(), t.Second())
}

// FormatClock formats ts as HH:MM in loc.
func FormatClock(ts float64, loc *time.Location) string {
	return msTime(ts, loc).Format("15:04")
}

// --- time zones ---------------------------------------------------------------

var zoneCache sync.Map // string -> *time.Location

// LoadZone loads (and caches) an IANA time zone by name.
func LoadZone(name string) (*time.Location, error) {
	if name == "" {
		// Go treats "" as UTC; JS Intl throws RangeError for it.
		return nil, fmt.Errorf("time: invalid time zone name %q", name)
	}
	if v, ok := zoneCache.Load(name); ok {
		return v.(*time.Location), nil
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	zoneCache.Store(name, loc)
	return loc, nil
}

// DayKeyOf returns the civil YYYY-MM-DD day key of ts in the named zone
// (js/day-axis.js dayKey).
func DayKeyOf(ts float64, zone string) (string, error) {
	loc, err := LoadZone(zone)
	if err != nil {
		return "", err
	}
	return msTime(ts, loc).Format("2006-01-02"), nil
}
