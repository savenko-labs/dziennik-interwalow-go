package main

import (
	"fmt"
	"strconv"
	"strings"

	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

func fmtPL1(v float64) string {
	return strings.Replace(fmt.Sprintf("%.1f", v), ".", ",", 1)
}

// --- Dzień tab --------------------------------------------------------------------

func (m *Model) atlasDayTab() app.UI {
	m.ensureTabDefaults()
	st := m.state()
	day := m.axisDate
	if day == "" {
		day = m.todayKey()
		m.axisDate = day
	}
	prof, err := journal.DayProfileOf(st, day, m.now())
	body := []app.UI{}

	// Date navigation (keeps the legacy #axisDate/#axisSummary ids).
	body = append(body, app.Div().Class("day-nav").Body(
		app.Button().ID("dayPrev").Attr("aria-label", "Poprzedni dzień").Text("←").
			OnClick(func(ctx app.Context, e app.Event) { m.shiftAxisDay(-1) }),
		app.Label().Body(
			app.Text("Dzień "),
			app.Input().Type("date").ID("axisDate").Value(day).
				OnChange(func(ctx app.Context, e app.Event) {
					m.expandedEntryID = ""
					m.hourSelSet = false
					m.axisDateChanged(ctx.JSSrc().Get("value").String())
				}).
				OnInput(func(ctx app.Context, e app.Event) {
					m.expandedEntryID = ""
					m.hourSelSet = false
					m.axisDateChanged(ctx.JSSrc().Get("value").String())
				}),
		),
		app.Button().ID("dayNext").Attr("aria-label", "Następny dzień").Text("→").
			OnClick(func(ctx app.Context, e app.Event) { m.shiftAxisDay(1) }),
		app.Button().ID("dayToday").Text("Dzisiaj").
			OnClick(func(ctx app.Context, e app.Event) {
				m.expandedEntryID = ""
				m.hourSelSet = false
				m.axisDateChanged(m.todayKey())
			}),
	))

	// 7-day strip ending on the selected day.
	strip := []app.UI{}
	for i := 6; i >= 0; i-- {
		d, derr := journal.AddDays(day, -i)
		if derr != nil {
			continue
		}
		strip = append(strip, m.weekStripDay(st, d, d == day))
	}
	body = append(body, app.Div().ID("weekStrip").Class("week-strip").Body(strip...))

	if err != nil {
		body = append(body, app.P().Class("muted").Text("Nieprawidłowa data: "+err.Error()))
		return app.Section().ID("atlasDayTab").Body(body...)
	}

	summary := fmt.Sprintf("Zapisano %s · pokrycie %d%%", durationText(prof.RecordedMs), int(prof.CoveragePct+0.5))
	body = append(body, app.P().ID("axisSummary").Text(summary))

	nums := []app.UI{}
	nums = append(nums, app.Span().Class("key-number").Text("Czas: "+durationText(prof.RecordedMs)))
	nums = append(nums, app.Span().Class("key-number").Text("Rozwój i ważne: "+durationText(prof.DevImportantMs)))
	nums = append(nums, app.Span().Class("key-number").Text("Rozproszenie: "+durationText(prof.DistractionMs)))
	body = append(body, app.Div().Class("key-numbers").Body(nums...))
	if !prof.HasAI {
		body = append(body, app.P().Class("muted").Text("brak oceny AI / bez oceny dla tego dnia"))
	} else if prof.CoveragePct < 100 {
		body = append(body, app.P().Class("muted").Text(
			fmt.Sprintf("Część dnia bez oceny AI (pokrycie %d%%).", int(prof.CoveragePct+0.5))))
	}

	// Hourly points chart with 3-way metric toggle.
	metricButtons := []app.UI{}
	for _, metric := range []string{"intensity", "novelty", "progress"} {
		met := metric
		metricButtons = append(metricButtons, app.Button().
			ID("metric-"+met).
			Attr("aria-pressed", strconv.FormatBool(m.hourMetric == met)).
			Class(map[bool]string{true: "chip chip-active", false: "chip"}[m.hourMetric == met]).
			Text(metricLabel(met)).
			OnClick(func(ctx app.Context, e app.Event) { m.setHourMetric(met) }))
	}
	body = append(body, app.Div().Class("chip-row").Body(metricButtons...))
	body = append(body, m.hourChart(prof))
	body = append(body, m.hourSummary(st, prof))

	// Worth axis from AI parts.
	body = append(body, m.dayAxis(st, prof))

	// Chronological entries.
	body = append(body, app.H3().Text("Wpisy"))
	if len(prof.Entries) == 0 {
		body = append(body, app.P().Class("muted").Text("Brak zapisów tego dnia."))
	}
	if m.desktop {
		for _, e := range prof.Entries {
			body = append(body, m.dayEntryRow(st, prof, e))
		}
		return app.Section().ID("atlasDayTab").Body(body...)
	}
	timelineEnd := prof.End
	today := m.todayKey()
	if day == today {
		timelineEnd = minDayTime(m.now(), prof.End)
	} else if day > today {
		timelineEnd = prof.Start
	}
	cursor := prof.Start
	for _, e := range prof.Entries {
		entryStart := maxDayTime(e.Start, prof.Start)
		entryEnd := minDayTime(e.End, prof.End)
		if entryStart > cursor {
			body = append(body, m.timelineGap(cursor, entryStart))
		}
		body = append(body, m.dayEntryRow(st, prof, e))
		if entryEnd > cursor {
			cursor = entryEnd
		}
	}
	if st.Current != nil && journal.DayKey(st.Current.Start, st.TimeZone) == day {
		start := maxDayTime(st.Current.Start, prof.Start)
		end := minDayTime(m.now(), prof.End)
		if end > start {
			if start > cursor {
				body = append(body, m.timelineGap(cursor, start))
			}
			runningNote := " · nieujęty w zapisanych sumach"
			for _, entry := range prof.Entries {
				if entry.Start < end && start < entry.End {
					runningNote += " · nakłada się na zapisany wpis"
					break
				}
			}
			body = append(body, app.Div().Class("day-entry day-entry-running").Body(
				app.Span().Class("entry-head").Text(journal.FormatTime(start, m.zoneLoc())[:5]+"–"+journal.FormatTime(end, m.zoneLoc())[:5]),
				app.Span().Text(" Trwa pomiar"),
				app.Span().Class("entry-meta").Text(" "+durationText(end-start)+runningNote),
			))
			if end > cursor {
				cursor = end
			}
		}
	}
	if cursor < timelineEnd {
		body = append(body, m.timelineGap(cursor, timelineEnd))
	}
	return app.Section().ID("atlasDayTab").Body(body...)
}

func (m *Model) timelineGap(from, to float64) app.UI {
	return app.P().Class("muted timeline-gap").Text(
		"Bez zapisu · " + journal.FormatTime(from, m.zoneLoc())[:5] + "–" +
			journal.FormatTime(to, m.zoneLoc())[:5] + " · " + durationText(to-from),
	)
}

func (m *Model) weekStripDay(st journal.State, day string, selected bool) app.UI {
	prof, err := journal.DayProfileOf(st, day, m.now())
	segs := []app.UI{}
	label := day
	if err == nil && prof.RecordedMs > 0 {
		for _, key := range journal.SortedWorthKeys(prof.WorthMs) {
			ms := prof.WorthMs[key]
			if ms <= 0 {
				continue
			}
			pct := ms * 100 / prof.RecordedMs
			segs = append(segs, app.Span().Class("strip-seg").
				Attr("style", fmt.Sprintf("height:%.1f%%;background:%s", pct, worthColorFor(key, key == "mixed"))))
		}
	}
	star := ""
	if err == nil && prof.HasAchievement {
		star = " ★"
	}
	aria := day + star
	if err == nil {
		aria += " · " + durationText(prof.RecordedMs)
	}
	cls := "strip-day"
	if selected {
		cls += " strip-selected"
	}
	d := day
	return app.Button().Class(cls).Attr("aria-label", aria).
		Attr("aria-current", strconv.FormatBool(selected)).
		OnClick(func(ctx app.Context, e app.Event) {
			m.expandedEntryID = ""
			m.hourSelSet = false
			m.axisDateChanged(d)
		}).
		Body(
			app.Span().Class("strip-bar").Body(segs...),
			app.Span().Class("strip-label").Text(label[5:]+star),
		)
}

func (m *Model) hourChart(prof journal.DayProfile) app.UI {
	bars := []app.UI{}
	for h := 0; h < 24; h++ {
		hour := h
		v, has := prof.Hours[h].Value(m.hourMetric)
		pct := 3.0
		cls := "hour-bar"
		if !has {
			cls += " hour-nodata"
			pct = 6
		} else {
			pct = v * 25
			if pct < 3 {
				pct = 3
			}
		}
		if m.hourSelSet && m.selectedHour == h {
			cls += " hour-selected"
		}
		aria := fmt.Sprintf("Godzina %d:00", h)
		if has {
			aria += fmt.Sprintf(", %s %s na 4", metricLabel(m.hourMetric), fmtPL1(v))
		} else {
			aria += ", brak danych"
		}
		bars = append(bars, app.Button().Class(cls).
			Attr("aria-label", aria).
			Attr("aria-pressed", strconv.FormatBool(m.hourSelSet && m.selectedHour == h)).
			OnClick(func(ctx app.Context, e app.Event) { m.toggleHour(hour) }).
			Body(app.Span().Class("hour-fill").Attr("style", fmt.Sprintf("height:%.0f%%", pct))))
	}
	labels := []app.UI{}
	for h := 0; h < 24; h += 3 {
		labels = append(labels, app.Span().Text(fmt.Sprintf("%d", h)))
	}
	return app.Div().Body(
		app.Div().Class("hour-bars").Body(bars...),
		app.Div().Class("hour-labels").Body(labels...),
	)
}

func (m *Model) hourSummary(st journal.State, prof journal.DayProfile) app.UI {
	if !m.hourSelSet {
		return app.Div().ID("hourSummary").Hidden(true)
	}
	h := m.selectedHour
	bounds := journal.DayHourBounds(st, prof.Day)
	v, has := prof.Hours[h].Value(m.hourMetric)
	head := fmt.Sprintf("Godzina %d:00–%d:00 · %s", h, h+1, metricLabel(m.hourMetric))
	if has {
		head += ": " + fmtPL1(v) + " / 4"
	} else {
		head += ": brak danych (tylko puste lub bez oceny)"
	}
	rows := []app.UI{app.P().Class("hour-summary-title").Text(head)}
	total := 0.0
	for _, e := range prof.Entries {
		lo := e.Start
		if bounds[h] > lo {
			lo = bounds[h]
		}
		hi := e.End
		if bounds[h+1] < hi {
			hi = bounds[h+1]
		}
		if hi <= lo {
			continue
		}
		total += hi - lo
		id := e.ID
		rows = append(rows, app.Button().Class("hour-entry").
			Text(m.entryDisplayTitle(st, e)+" · "+durationText(hi-lo)).
			OnClick(func(ctx app.Context, e app.Event) { m.toggleDayEntry(id) }))
	}
	rows = append(rows, app.P().Class("muted").Text("Zapisano o tej godzinie: "+durationText(total)))
	return app.Div().ID("hourSummary").Body(rows...)
}

func (m *Model) dayAxis(st journal.State, prof journal.DayProfile) app.UI {
	slices, err := journal.DayAxisSlices(st, prof.Day)
	segs := []app.UI{}
	rows := []app.UI{}
	span := prof.End - prof.Start
	prevEnd := prof.Start
	loc := m.zoneLoc()
	addSeg := func(from, to float64, code, entryID, partTitle string, mixed, unalloc, running bool) {
		if to <= from || span <= 0 {
			return
		}
		color := worthColorFor(code, unalloc)
		label := worthLabel(code)
		if running {
			color = "#366bcd"
			label = "Trwa"
		} else if mixed && unalloc {
			label = "Mieszane (bez podziału)"
		}
		width := (to - from) * 100 / span
		margin := (from - prevEnd) * 100 / span
		if margin < 0 {
			margin = 0
		}
		prevEnd = to
		style := fmt.Sprintf("width:%.2f%%;margin-inline-start:%.2f%%;background:%s", width, margin, color)
		cls := "axis-seg"
		if unalloc {
			cls += " hatch"
		}
		title := journal.FormatTime(from, loc)[:5] + "–" + journal.FormatTime(to, loc)[:5] + " · " + label
		if partTitle != "" {
			title += " · " + partTitle
		}
		text := journal.FormatTime(from, loc)[:5] + "–" + journal.FormatTime(to, loc)[:5] + " · " + label + " · " + durationText(to-from)
		if partTitle != "" {
			text += " · " + partTitle
		}
		if entryID != "" {
			id := entryID
			segs = append(segs, app.Button().Class(cls).Attr("style", style).Attr("aria-label", title).
				OnClick(func(ctx app.Context, e app.Event) { m.toggleDayEntry(id) }))
			rows = append(rows, app.Button().Class("axis-part").Attr("style", "--segment:"+color).Text(text).
				OnClick(func(ctx app.Context, e app.Event) { m.toggleDayEntry(id) }))
		} else {
			segs = append(segs, app.Span().Class(cls).Attr("style", style).Attr("title", title))
			rows = append(rows, app.P().Class("axis-part").Attr("style", "--segment:"+color).Text(text))
		}
	}
	if err == nil {
		for _, s := range slices {
			addSeg(s.From, s.To, s.Worth, s.EntryID, s.PartTitle, s.Mixed, s.Unallocated, false)
		}
	}
	if st.Current != nil {
		from := st.Current.Start
		if prof.Start > from {
			from = prof.Start
		}
		to := m.now()
		if prof.End < to {
			to = prof.End
		}
		// Only append when it starts at/after the last segment end region.
		if to > from {
			addSeg(from, to, "", "", "", false, false, true)
		}
	}
	return app.Div().Body(
		app.P().Class("axis-title").Text("Oś dnia według oceny AI"),
		app.Div().ID("dayAxis").Class("day-axis").Body(segs...),
		app.Div().ID("dayParts").Body(rows...),
	)
}

func (m *Model) dayEntryRow(st journal.State, prof journal.DayProfile, e journal.Entry) app.UI {
	loc := m.zoneLoc()
	title := m.entryDisplayTitle(st, e)
	if title == "" {
		title = "Bez notatki"
	}
	lo := e.Start
	if prof.Start > lo {
		lo = prof.Start
	}
	hi := e.End
	if prof.End < hi {
		hi = prof.End
	}
	badges := []app.UI{}
	if e.AI != nil && e.AI.Achievement != nil {
		badges = append(badges, app.Span().Class("badge-star").Text("★ "+starText(e.AI.Achievement.Stars)))
	}
	if e.AI != nil && e.AI.Mixed {
		badges = append(badges, app.Span().Class("badge-mixed").Text("mieszane"))
	}
	if !m.desktop && overlapsOtherEntry(prof.Entries, e) {
		badges = append(badges, app.Span().Class("badge-mixed").Text("nakłada się na inny wpis"))
	}
	if w := journal.AIWorth(e); w != "" {
		badges = append(badges, app.Span().Class("badge-worth").Attr("style", "--segment:"+worthColors[w]).Text(worthLabel(w)))
	}
	expanded := m.expandedEntryID == e.ID
	cls := "day-entry"
	if expanded {
		cls += " day-entry-open"
	}
	id := e.ID
	main := app.Button().ID("day-entry-"+e.ID).Class(cls).
		Attr("aria-expanded", strconv.FormatBool(expanded)).
		Attr("style", "border-inline-start:5px solid "+worthColorFor(journal.AIWorth(e), e.AI != nil && e.AI.Mixed && len(e.AI.Parts) == 0)).
		OnClick(func(ctx app.Context, ev app.Event) { m.toggleDayEntry(id) }).
		Body(
			app.Span().Class("entry-head").Text(journal.FormatTime(lo, loc)[:5]+"–"+journal.FormatTime(hi, loc)[:5]),
			app.Span().Text(" "+title),
			app.Span().Class("entry-meta").Body(append([]app.UI{
				app.Span().Text(durationText(hi - lo)),
			}, badges...)...),
		)
	var detail app.UI = app.Div()
	if expanded {
		detail = m.dayEntryDetail(st, e, hi-lo)
	}
	return app.Div().Body(main, detail)
}

func overlapsOtherEntry(entries []journal.Entry, entry journal.Entry) bool {
	for _, other := range entries {
		if other.ID != entry.ID && other.Start < entry.End && entry.Start < other.End {
			return true
		}
	}
	return false
}

func maxDayTime(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func minDayTime(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}

func pointsDots(v *int) string {
	if v == nil {
		return "brak oceny"
	}
	filled := strings.Repeat("●", *v)
	empty := strings.Repeat("○", 4-*v)
	return fmt.Sprintf("%s%s (%d/4)", filled, empty, *v)
}

func (m *Model) dayEntryDetail(st journal.State, e journal.Entry, dayMs float64) app.UI {
	out := []app.UI{}
	out = append(out, app.P().Text("Notatka: "+orEmpty(e.Note, "Bez notatki")))
	if e.AI == nil || journal.IsEmptyEntryAI(e.AI) {
		out = append(out, app.P().Class("muted").Text("brak oceny AI / bez oceny"))
	} else {
		if w := journal.AIWorth(e); w != "" {
			out = append(out, app.P().Text("Ocena AI: "+worthLabel(w)))
		} else {
			out = append(out, app.P().Class("muted").Text("Ocena AI: bez oceny (worth nieznane)"))
		}
	}
	if e.AI != nil && len(e.AI.Parts) > 0 {
		rows := []app.UI{app.P().Text("Części:")}
		for _, p := range e.AI.Parts {
			minText := "podział nieznany"
			if p.Minutes != nil {
				minText = "~" + durationText(*p.Minutes*60000)
			}
			w := "bez oceny"
			if p.Worth != nil {
				w = worthLabel(*p.Worth)
			}
			label := p.Title
			if label == "" {
				label = "(bez nazwy)"
			}
			rows = append(rows, app.P().Class("part-line").Text(minText+" · "+w+" · "+label))
		}
		out = append(out, rows...)
	}
	if e.AI != nil && len(e.AI.Tags) > 0 {
		chips := []app.UI{}
		for _, t := range e.AI.Tags {
			chips = append(chips, app.Span().Class("tag").Text(tagLabel(t)))
		}
		out = append(out, app.P().Body(append([]app.UI{app.Span().Text("Tagi: ")}, chips...)...))
	}
	if e.AI != nil && e.AI.Points != nil {
		p := e.AI.Points
		out = append(out,
			app.P().Text(metricLabel("intensity")+": "+pointsDots(p.Intensity)),
			app.P().Text(metricLabel("novelty")+": "+pointsDots(p.Novelty)),
			app.P().Text(metricLabel("progress")+": "+pointsDots(p.Progress)),
		)
	}
	if e.AI != nil && e.AI.Achievement != nil {
		a := e.AI.Achievement
		out = append(out, app.P().Text("Osiągnięcie "+kindGlyph(a.Kind)+" "+kindLabel(a.Kind)+" "+starText(a.Stars)+": "+a.Text))
	}
	out = append(out, m.entryDetailBlock(e)...)
	return app.Div().Class("day-entry-detail").Body(out...)
}
