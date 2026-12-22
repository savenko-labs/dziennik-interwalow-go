package main

import (
	"fmt"
	"strconv"

	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// --- Postęp tab ---------------------------------------------------------------------

func (m *Model) atlasProgressTab() app.UI {
	m.ensureTabDefaults()
	st := m.state()
	body := []app.UI{app.P().Class("tab-question").Text("Co rzeczywiście zmieniło się w moim życiu?")}

	modeButtons := []app.UI{}
	for _, mode := range []string{"month", "all"} {
		md := mode
		label := "Miesiąc"
		if md == "all" {
			label = "Wszystko"
		}
		modeButtons = append(modeButtons, app.Button().ID("progressMode-"+md).
			Attr("aria-pressed", strconv.FormatBool(m.progressMode == md)).
			Class(map[bool]string{true: "chip chip-active", false: "chip"}[m.progressMode == md]).
			Text(label).
			OnClick(func(ctx app.Context, e app.Event) {
				m.progressMode = md
				m.progressOffset = 0
				m.dispatch("analysis")
			}))
	}
	body = append(body, app.Div().Class("chip-row").Body(modeButtons...))

	var fromMs, toMs float64
	if m.progressMode == "month" {
		startDay, _, f, t := m.periodBounds("month", m.progressOffset)
		fromMs, toMs = f, t
		body = append(body, app.Div().Class("period-nav").Body(
			app.Button().ID("progressPrev").Attr("aria-label", "Poprzedni miesiąc").Text("←").
				OnClick(func(ctx app.Context, e app.Event) { m.progressOffset--; m.dispatch("analysis") }),
			app.Span().Text(monthLabel(startDay)),
			app.Button().ID("progressNext").Attr("aria-label", "Następny miesiąc").Text("→").
				OnClick(func(ctx app.Context, e app.Event) { m.progressOffset++; m.dispatch("analysis") }),
		))
	} else {
		fromMs, toMs = 0, 8.64e15
	}

	items := journal.AchievementsInRange(st, fromMs, toMs)
	counts := journal.AchievementCounts(items)

	// Positive kind counts (failed_attempt excluded).
	kindRows := []app.UI{}
	for _, kind := range []string{"milestone", "closure", "discovery", "increment"} {
		kindRows = append(kindRows, app.Span().Class("key-number").
			Text(fmt.Sprintf("%s %s: %d", kindGlyph(kind), kindLabel(kind), counts[kind])))
	}
	body = append(body, app.Div().Class("key-numbers").Body(kindRows...))
	if len(items) == 0 {
		body = append(body, app.P().Class("muted").Text("brak oceny AI / bez oceny — brak osiągnięć w tym okresie"))
	}

	// Areas: time spent vs achievements side by side; tap filters timeline.
	stats := journal.ActivityStats(st)
	type areaRow struct {
		name string
		ms   float64
		ach  int
	}
	areas := []areaRow{}
	areaIndex := map[string]int{}
	for _, row := range stats.Rows {
		if row.Cluster.ParentID != nil && *row.Cluster.ParentID != "" {
			continue
		}
		areaIndex[row.Cluster.Name] = len(areas)
		areas = append(areas, areaRow{name: row.Cluster.Name, ms: row.AllocatedMs})
	}
	for _, it := range items {
		if it.Kind == "failed_attempt" || it.Area == "" {
			continue
		}
		if idx, ok := areaIndex[it.Area]; ok {
			areas[idx].ach++
		} else {
			areaIndex[it.Area] = len(areas)
			areas = append(areas, areaRow{name: it.Area, ach: 1})
		}
	}
	if len(areas) > 0 {
		rows := []app.UI{app.H3().Text("Obszary: czas i osiągnięcia")}
		for _, ar := range areas {
			name := ar.name
			cls := "area-row"
			if m.progressArea == name {
				cls += " area-active"
			}
			rows = append(rows, app.Button().Class(cls).
				Attr("aria-pressed", strconv.FormatBool(m.progressArea == name)).
				Text(fmt.Sprintf("%s · %s · %d osiągnięć", name, durationText(ar.ms), ar.ach)).
				OnClick(func(ctx app.Context, e app.Event) {
					if m.progressArea == name {
						m.progressArea = ""
					} else {
						m.progressArea = name
					}
					m.dispatch("analysis")
				}))
		}
		body = append(body, app.Div().Body(rows...))
	}

	// Timeline grouped by month, newest first.
	monthsOrder := []string{}
	byMonth := map[string][]journal.AchievementItem{}
	failedByMonth := map[string][]journal.AchievementItem{}
	for _, it := range items {
		if m.progressArea != "" && it.Area != m.progressArea {
			continue
		}
		key := it.Day
		if len(key) > 7 {
			key = key[:7] + "-01"
		}
		if it.Kind == "failed_attempt" {
			if _, ok := failedByMonth[key]; !ok {
				monthsOrder = append(monthsOrder, key)
			}
			failedByMonth[key] = append(failedByMonth[key], it)
			continue
		}
		if _, ok := byMonth[key]; !ok {
			if _, dup := failedByMonth[key]; !dup {
				monthsOrder = append(monthsOrder, key)
			}
		}
		byMonth[key] = append(byMonth[key], it)
	}
	// Newest month first (items already newest-first, months keep encounter order).
	timeline := []app.UI{}
	if m.progressArea != "" {
		timeline = append(timeline, app.P().Class("muted").Text("Filtr obszaru: "+m.progressArea+" (dotknij ponownie, aby wyczyścić)"))
	}
	for _, month := range monthsOrder {
		list := byMonth[month]
		failed := failedByMonth[month]
		if len(list) == 0 && len(failed) == 0 {
			continue
		}
		group := []app.UI{app.H3().Text(monthLabel(month))}
		for _, it := range list {
			group = append(group, m.progressItem(it))
		}
		if len(failed) > 0 {
			failedRows := []app.UI{}
			for _, it := range failed {
				failedRows = append(failedRows, m.progressItem(it))
			}
			group = append(group, app.Details().Class("failed-section").Body(
				append([]app.UI{app.Summary().Text(fmt.Sprintf("Nieudane próby (%d)", len(failed)))}, failedRows...)...,
			))
		}
		timeline = append(timeline, app.Div().Class("progress-month").Body(group...))
	}
	if len(timeline) == 0 && len(items) > 0 && m.progressArea != "" {
		timeline = append(timeline, app.P().Class("muted").Text("Brak osiągnięć w tym obszarze."))
	}
	body = append(body, timeline...)
	return app.Section().ID("atlasProgressTab").Body(body...)
}

func (m *Model) progressItem(it journal.AchievementItem) app.UI {
	day, entryID := it.Day, it.EntryID
	area := ""
	if it.Area != "" {
		area = " · " + it.Area
	}
	note := ""
	if it.Note != "" && it.Note != it.Title {
		note = " · " + it.Note
	}
	return app.Button().Class("progress-item").
		OnClick(func(ctx app.Context, e app.Event) { m.jumpToDayEntry(day, entryID) }).
		Body(
			app.Span().Class("progress-kind").Text(kindGlyph(it.Kind)+" "+kindLabel(it.Kind)),
			app.Span().Text(" "+it.Text),
			app.Span().Class("muted").Text(" — "+it.Title+note),
			app.Span().Class("tag").Text(durationText(it.DurationMs)),
			app.Span().Class("muted").Text(area),
		)
}
