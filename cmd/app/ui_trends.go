package main

import (
	"fmt"
	"strconv"
	"time"

	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// --- Overview and category trends --------------------------------------------------

func (m *Model) atlasOverview() app.UI {
	m.ensureTabDefaults()
	st := m.state()
	startDay, endDay, fromMs, toMs := m.periodBounds(m.trendMode, m.trendOffset)
	label := startDay + " – " + endDay
	if m.trendMode == "month" {
		label = monthLabel(startDay)
	}
	nav := []app.UI{}
	for _, mode := range []string{"week", "month"} {
		md := mode
		text := "Tydzień"
		if md == "month" {
			text = "Miesiąc"
		}
		nav = append(nav, app.Button().ID("trendMode-"+md).
			Attr("aria-pressed", strconv.FormatBool(m.trendMode == md)).
			Class(map[bool]string{true: "chip chip-active", false: "chip"}[m.trendMode == md]).
			Text(text).OnClick(func(ctx app.Context, e app.Event) { m.trendMode = md; m.trendOffset = 0; m.dispatch("analysis") }))
	}
	nav = append(nav,
		app.Button().ID("trendPrev").Attr("aria-label", "Poprzedni okres").Text("←").
			OnClick(func(ctx app.Context, e app.Event) { m.trendOffset--; m.dispatch("analysis") }),
		app.Span().Text(label),
		app.Button().ID("trendNext").Attr("aria-label", "Następny okres").Text("→").
			OnClick(func(ctx app.Context, e app.Event) { m.trendOffset++; m.dispatch("analysis") }),
	)
	recorded := journal.RecordedMs(st, fromMs, toMs)
	chart := m.trendWeek(st, startDay, fromMs, toMs)
	if m.trendMode == "month" {
		chart = m.trendMonth(st, startDay, endDay)
	}
	body := []app.UI{
		app.Div().Class("period-nav").Body(nav...),
		app.P().Class("key-number").Text("Zapisano: " + durationText(recorded)),
		app.P().Class("muted").Text("To suma zamkniętych wpisów; nakładające się wpisy liczą się osobno. Bieżący pomiar nie jest wliczony."),
		chart,
		m.trendProportions(st, fromMs, toMs, m.trendMode, m.trendOffset),
	}
	body = append(body, m.overviewTopActivities(st, fromMs, toMs)...)
	if st.Current != nil {
		body = append(body, app.P().Class("muted").Text("Trwa pomiar — jego czas nie jest jeszcze uwzględniony."))
	}
	return app.Section().ID("atlasOverviewTab").Body(body...)
}

func (m *Model) atlasTrendsTab() app.UI {
	m.ensureTabDefaults()
	st := m.state()
	startDay, endDay, fromMs, toMs := m.periodBounds(m.trendMode, m.trendOffset)
	body := []app.UI{app.P().Class("tab-question").Text("Jak zmienia się sposób, w jaki żyję?")}

	modeButtons := []app.UI{}
	for _, mode := range []string{"week", "month"} {
		md := mode
		label := "Tydzień"
		if md == "month" {
			label = "Miesiąc"
		}
		modeButtons = append(modeButtons, app.Button().ID("trendMode-"+md).
			Attr("aria-pressed", strconv.FormatBool(m.trendMode == md)).
			Class(map[bool]string{true: "chip chip-active", false: "chip"}[m.trendMode == md]).
			Text(label).
			OnClick(func(ctx app.Context, e app.Event) {
				m.trendMode = md
				m.trendOffset = 0
				m.dispatch("analysis")
			}))
	}
	periodLabel := startDay + " – " + endDay
	if m.trendMode == "month" {
		periodLabel = monthLabel(startDay)
	}
	body = append(body, app.Div().Class("chip-row").Body(modeButtons...))
	body = append(body, app.Div().Class("period-nav").Body(
		app.Button().ID("trendPrev").Attr("aria-label", "Poprzedni okres").Text("←").
			OnClick(func(ctx app.Context, e app.Event) { m.trendOffset--; m.dispatch("analysis") }),
		app.Span().Text(periodLabel),
		app.Button().ID("trendNext").Attr("aria-label", "Następny okres").Text("→").
			OnClick(func(ctx app.Context, e app.Event) { m.trendOffset++; m.dispatch("analysis") }),
	))

	if m.trendMode == "week" {
		body = append(body, m.trendWeek(st, startDay, fromMs, toMs))
	} else {
		body = append(body, m.trendMonth(st, startDay, endDay))
	}
	body = append(body, m.trendProportions(st, fromMs, toMs, m.trendMode, m.trendOffset))
	body = append(body, m.trendPoints(st, startDay, m.trendMode))
	body = append(body, m.trendPatterns(st, fromMs, toMs))
	return app.Section().ID("atlasTrendsTab").Body(body...)
}

func (m *Model) trendWeek(st journal.State, startDay string, fromMs, toMs float64) app.UI {
	cols := []app.UI{}
	for i := 0; i < 7; i++ {
		day, err := journal.AddDays(startDay, i)
		if err != nil {
			continue
		}
		prof, perr := journal.DayProfileOf(st, day, m.now())
		segs := []app.UI{}
		if perr == nil && prof.RecordedMs > 0 {
			for _, key := range journal.SortedWorthKeys(prof.WorthMs) {
				ms := prof.WorthMs[key]
				if ms <= 0 {
					continue
				}
				pct := ms * 100 / prof.RecordedMs
				segs = append(segs, app.Span().Class("stack-seg").
					Attr("style", fmt.Sprintf("height:%.1f%%;background:%s", pct, worthColorFor(key, key == "mixed"))))
			}
		}
		star := ""
		if perr == nil && prof.HasAchievement {
			star = " ★"
		}
		d := day
		cols = append(cols, app.Button().Class("stack-col").Attr("aria-label", day+star).
			OnClick(func(ctx app.Context, e app.Event) { m.jumpToDayEntry(d, "") }).
			Body(
				app.Span().Class("stack-bar").Body(segs...),
				app.Span().Class("stack-label").Text(day[8:]+star),
			))
	}
	return app.Div().ID("trendWeek").Class("stack-row").Body(cols...)
}

func (m *Model) trendMonth(st journal.State, startDay, endDay string) app.UI {
	loc := m.zoneLoc()
	first, err := time.ParseInLocation("2006-01-02", startDay, loc)
	if err != nil {
		return app.P().Text("Nieprawidłowy okres.")
	}
	offset := (int(first.Weekday()) + 6) % 7 // Mon=0
	cells := []app.UI{}
	for _, name := range []string{"Pn", "Wt", "Śr", "Cz", "Pt", "So", "Nd"} {
		cells = append(cells, app.Span().Class("cal-head").Text(name))
	}
	for i := 0; i < offset; i++ {
		cells = append(cells, app.Span().Class("cal-empty"))
	}
	for day := startDay; day < endDay; {
		d := day
		prof, perr := journal.DayProfileOf(st, d, m.now())
		bg := "background:var(--card)"
		star := ""
		if perr == nil {
			if dom := journal.DominantWorth(prof); dom != "" {
				bg = "background:" + worthColors[dom]
			} else if prof.RecordedMs > 0 {
				bg = "background:" + worthColors["unknown"]
			}
			if prof.HasAchievement {
				star = " ★"
			}
		}
		cells = append(cells, app.Button().Class("cal-cell").Attr("style", bg).
			Attr("aria-label", d+star).
			OnClick(func(ctx app.Context, e app.Event) { m.jumpToDayEntry(d, "") }).
			Text(d[8:]+star))
		next, nerr := journal.AddDays(d, 1)
		if nerr != nil {
			break
		}
		day = next
	}
	return app.Div().ID("trendMonth").Class("cal-grid").Body(cells...)
}

func (m *Model) trendProportions(st journal.State, fromMs, toMs float64, mode string, offset int) app.UI {
	if m.desktop {
		return m.desktopTrendProportions(st, fromMs, toMs, mode, offset)
	}
	totals := journal.WorthTotals(st, fromMs, toMs)
	recorded := journal.RecordedMs(st, fromMs, toMs)
	segs := []app.UI{}
	legend := []app.UI{}
	if recorded <= 0 {
		legend = append(legend, app.P().Class("muted").Text("brak oceny AI / bez oceny w tym okresie"))
	}
	keys := journal.SortedWorthKeys(totals)
	prevTotals := map[string]float64{}
	hasPrev := false
	if m.trendShowPrev {
		_, _, pFrom, pTo := m.periodBounds(mode, offset-1)
		prevTotals = journal.WorthTotals(st, pFrom, pTo)
		hasPrev = true
	}
	for _, key := range keys {
		ms := totals[key]
		if ms <= 0 || recorded <= 0 {
			continue
		}
		pct := ms * 100 / recorded
		segs = append(segs, app.Span().Class("prop-seg").
			Attr("title", worthLabel(key)).
			Attr("style", fmt.Sprintf("width:%.1f%%;background:%s", pct, worthColorFor(key, key == "mixed"))))
		row := fmt.Sprintf("%s: %s (%.0f%%)", worthLabel(key), hoursText(ms), pct)
		if hasPrev {
			deltaH := (ms - prevTotals[key]) / 3600000
			sign := "+"
			if deltaH < 0 {
				sign = "−"
				deltaH = -deltaH
			}
			row += fmt.Sprintf(" · %s%.1f godz. vs poprzedni", sign, deltaH)
		}
		sources := []app.UI{}
		for _, entry := range st.Entries {
			lo := maxEntryTime(entry.Start, fromMs)
			hi := minEntryTime(entry.End, toMs)
			if hi <= lo {
				continue
			}
			matches := false
			for _, slice := range journal.EntrySlices(entry, fromMs, toMs) {
				if journal.SliceBucket(slice) == key && slice.To > slice.From {
					matches = true
					break
				}
			}
			if !matches {
				continue
			}
			day, entryID := journal.DayKey(entry.Start, st.TimeZone), entry.ID
			title := m.entryDisplayTitle(st, entry)
			if title == "" {
				title = "Bez notatki"
			}
			sources = append(sources, app.Button().Class("history-link").
				Text(journal.FormatDate(entry.Start, m.zoneLoc())+" · "+title+" · "+durationText(hi-lo)).
				OnClick(func(ctx app.Context, e app.Event) { m.jumpToDayEntry(day, entryID) }))
		}
		legend = append(legend, app.Details().Class("legend-row").Body(
			app.Summary().Text(row),
			app.Div().Body(sources...),
		))
	}
	sportMs, socialMs := journal.TagHoursMs(st, fromMs, toMs)
	out := []app.UI{
		app.H3().Text("Proporcje"),
		app.Div().ID("trendProp").Class("prop-bar").Body(segs...),
		app.Div().Body(legend...),
		app.Button().ID("trendPrevToggle").Attr("aria-pressed", strconv.FormatBool(m.trendShowPrev)).
			Text("Pokaż zmianę wobec poprzedniego okresu").
			OnClick(func(ctx app.Context, e app.Event) { m.trendShowPrev = !m.trendShowPrev; m.dispatch("analysis") }),
		m.tagSourceDetails(st, fromMs, toMs, "sport", "Sport", sportMs),
		m.tagSourceDetails(st, fromMs, toMs, "social", "Z ludźmi", socialMs),
		app.P().Class("muted").Text("Sport i czas z ludźmi nakładają się na kategorie powyżej; ich sum nie dodawaj do kategorii."),
	}
	return app.Div().Body(out...)
}

// desktopTrendProportions retains the shared desktop Atlas rendering from
// before the phone-only redesign.
func (m *Model) desktopTrendProportions(st journal.State, fromMs, toMs float64, mode string, offset int) app.UI {
	totals := journal.WorthTotals(st, fromMs, toMs)
	recorded := journal.RecordedMs(st, fromMs, toMs)
	segs := []app.UI{}
	legend := []app.UI{}
	if recorded <= 0 {
		legend = append(legend, app.P().Class("muted").Text("brak oceny AI / bez oceny w tym okresie"))
	}
	keys := journal.SortedWorthKeys(totals)
	prevTotals := map[string]float64{}
	hasPrev := false
	if m.trendShowPrev {
		_, _, pFrom, pTo := m.periodBounds(mode, offset-1)
		prevTotals = journal.WorthTotals(st, pFrom, pTo)
		hasPrev = true
	}
	for _, key := range keys {
		ms := totals[key]
		if ms <= 0 || recorded <= 0 {
			continue
		}
		pct := ms * 100 / recorded
		segs = append(segs, app.Span().Class("prop-seg").
			Attr("title", worthLabel(key)).
			Attr("style", fmt.Sprintf("width:%.1f%%;background:%s", pct, worthColorFor(key, key == "mixed"))))
		row := fmt.Sprintf("%s: %s (%.0f%%)", worthLabel(key), hoursText(ms), pct)
		if hasPrev {
			deltaH := (ms - prevTotals[key]) / 3600000
			sign := "+"
			if deltaH < 0 {
				sign = "−"
				deltaH = -deltaH
			}
			row += fmt.Sprintf(" · %s%.1f godz. vs poprzedni", sign, deltaH)
		}
		legend = append(legend, app.P().Class("legend-row").Text(row))
	}
	sportMs, socialMs := journal.TagHoursMs(st, fromMs, toMs)
	return app.Div().Body(
		app.H3().Text("Proporcje"),
		app.Div().ID("trendProp").Class("prop-bar").Body(segs...),
		app.Div().Body(legend...),
		app.Button().ID("trendPrevToggle").Attr("aria-pressed", strconv.FormatBool(m.trendShowPrev)).
			Text("Pokaż zmianę wobec poprzedniego okresu").
			OnClick(func(ctx app.Context, e app.Event) { m.trendShowPrev = !m.trendShowPrev; m.dispatch("analysis") }),
		app.P().Text("Sport: "+hoursText(sportMs)+" · Z ludźmi: "+hoursText(socialMs)),
		app.P().Class("muted").Text("Sport i czas z ludźmi nakładają się na kategorie powyżej."),
	)
}

func (m *Model) tagSourceDetails(st journal.State, from, to float64, tag, label string, total float64) app.UI {
	rows := []app.UI{}
	for _, entry := range st.Entries {
		if entry.AI == nil || entry.End <= from || entry.Start >= to {
			continue
		}
		hasTag := false
		for _, candidate := range entry.AI.Tags {
			if candidate == tag {
				hasTag = true
				break
			}
		}
		if !hasTag {
			continue
		}
		lo, hi := maxEntryTime(entry.Start, from), minEntryTime(entry.End, to)
		if hi <= lo {
			continue
		}
		day, entryID := journal.DayKey(entry.Start, st.TimeZone), entry.ID
		title := m.entryDisplayTitle(st, entry)
		if title == "" {
			title = "Bez notatki"
		}
		rows = append(rows, app.Button().Class("history-link").
			Text(journal.FormatDate(entry.Start, m.zoneLoc())+" · "+title+" · "+durationText(hi-lo)).
			OnClick(func(ctx app.Context, e app.Event) { m.jumpToDayEntry(day, entryID) }))
	}
	return app.Details().Class("legend-row").Body(
		app.Summary().Text(label+": "+hoursText(total)),
		app.Div().Body(rows...),
	)
}

func maxEntryTime(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func minEntryTime(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func (m *Model) trendPoints(st journal.State, startDay, mode string) app.UI {
	days := 7
	if mode == "month" {
		days = 28
	}
	daily := journal.DailyPoints(st, startDay, days, m.hourMetric)
	points := daily
	if mode == "month" {
		points = journal.WeeklyPoints(daily)
	}
	bars := []app.UI{}
	maxV := 4.0
	for _, p := range points {
		pct := 6.0
		cls := "points-bar hour-nodata"
		if p.Has {
			cls = "points-bar"
			pct = p.Value * 100 / maxV
			if pct < 3 {
				pct = 3
			}
		}
		aria := p.Day
		if p.Has {
			aria += ": " + fmtPL1(p.Value) + " / 4"
		} else {
			aria += ": brak danych"
		}
		bars = append(bars, app.Span().Class(cls).Attr("style", fmt.Sprintf("height:%.0f%%", pct)).Attr("aria-label", aria).Attr("title", aria))
	}
	texts := []app.UI{}
	for _, p := range points {
		if p.Has {
			texts = append(texts, app.Span().Text(p.Day[5:]+" "+fmtPL1(p.Value)))
		} else {
			texts = append(texts, app.Span().Text(p.Day[5:]+" —"))
		}
	}
	metricButtons := []app.UI{}
	for _, metric := range []string{"intensity", "novelty", "progress"} {
		met := metric
		metricButtons = append(metricButtons, app.Button().
			Attr("aria-pressed", strconv.FormatBool(m.hourMetric == met)).
			Class(map[bool]string{true: "chip chip-active", false: "chip"}[m.hourMetric == met]).
			Text(metricLabel(met)).
			OnClick(func(ctx app.Context, e app.Event) { m.setHourMetric(met) }))
	}
	return app.Div().Body(
		app.H3().Text("Punkty: "+metricLabel(m.hourMetric)),
		app.Div().Class("chip-row").Body(metricButtons...),
		app.Div().Class("points-bars").Body(bars...),
		app.P().Class("points-text").Body(texts...),
	)
}

func (m *Model) trendPatterns(st journal.State, fromMs, toMs float64) app.UI {
	transitions := journal.WorthTransitions(st, fromMs, toMs)
	out := []app.UI{
		app.H3().Text("Wzorce"),
		app.P().Class("muted").Text("Zaobserwowane przejścia między wpisami (opis, nie związek przyczynowy)."),
	}
	if len(transitions) == 0 {
		out = append(out, app.P().Class("muted").Text("Brak wystarczających danych do wykrycia wzorców."))
		return app.Div().Body(out...)
	}
	shown := transitions
	if len(shown) > 3 {
		shown = shown[:3]
	}
	for _, tr := range shown {
		key := tr.From + "->" + tr.To
		k := key
		text := fmt.Sprintf("Po „%s” najczęściej „%s” (%d z %d przypadków)",
			worthLabel(tr.From), worthLabel(tr.To), tr.Count, tr.Denominator)
		children := []app.UI{
			app.Button().Class("pattern-toggle").Attr("aria-expanded", strconv.FormatBool(m.patternsKey == k)).
				Text(text).
				OnClick(func(ctx app.Context, e app.Event) {
					if m.patternsKey == k {
						m.patternsKey = ""
					} else {
						m.patternsKey = k
					}
					m.dispatch("analysis")
				}),
		}
		if m.patternsKey == k {
			occ := journal.TransitionOccurrences(st, fromMs, toMs, tr.From, tr.To)
			dates := []string{}
			for _, at := range occ {
				day := journal.DayKey(at, st.TimeZone)
				if day != "" && !containsStr(dates, day) {
					dates = append(dates, day)
				}
			}
			if len(dates) == 0 {
				children = append(children, app.P().Class("muted").Text("Brak dat."))
			}
			for _, d := range dates {
				dd := d
				children = append(children, app.Button().Class("history-link").
					Text(journal.FormatDate(journalDayStart(m, d), m.zoneLoc())).
					OnClick(func(ctx app.Context, e app.Event) { m.jumpToDayEntry(dd, "") }))
			}
		}
		out = append(out, app.Div().Class("pattern-card").Body(children...))
	}
	return app.Div().Body(out...)
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func journalDayStart(m *Model, day string) float64 {
	start, _, _ := journal.DayBounds(m.state(), day)
	return start + 43200000
}
