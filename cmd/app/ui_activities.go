package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// --- Aktywności tab ------------------------------------------------------------------

func (m *Model) atlasActivitiesTab() app.UI {
	if m.desktop {
		return m.atlasDesktopActivitiesTab()
	}
	m.ensureTabDefaults()
	st := m.state()
	res := journal.ActivityStats(st)
	body := []app.UI{
		app.P().Class("tab-question").Text("Na co przeznaczam czas?"),
		app.P().Class("muted").Text("Grupy używają dokładnie pasującego tytułu AI albo notatki. Różne nazwy nie są łączone, a identyczne etykiety mogą opisywać różne rzeczy."),
		app.P().Class("muted").Text("Czas to suma zamkniętych wpisów; nakładające się wpisy liczą się osobno. Trwający pomiar nie jest wliczony."),
		labeledInput("Szukaj aktywności ", app.Input().Type("search").ID("activitySearch").Value(m.activityQuery).
			OnInput(func(ctx app.Context, e app.Event) {
				m.activityQuery = ctx.JSSrc().Get("value").String()
				m.dispatch("analysis")
			})),
	}
	if m.activityPeriod == "" {
		m.activityPeriod = "week"
	}
	activityFrom, activityTo := m.activityBounds()
	periodLabel := "Całość"
	if m.activityPeriod != "all" {
		activityStart, _, _, _ := m.periodBounds(m.activityPeriod, m.activityOffset)
		periodLabel = activityStart
		if m.activityPeriod == "month" {
			periodLabel = monthLabel(activityStart)
		} else {
			_, activityEnd, _, _ := m.periodBounds(m.activityPeriod, m.activityOffset)
			periodLabel += " – " + activityEnd
		}
	}
	periodButtons := []app.UI{}
	for _, period := range []struct{ id, label string }{{"week", "Tydzień"}, {"month", "Miesiąc"}, {"all", "Całość"}} {
		p := period
		periodButtons = append(periodButtons, app.Button().ID("activityPeriod-"+p.id).
			Attr("aria-pressed", strconv.FormatBool(m.activityPeriod == p.id)).
			Class(map[bool]string{true: "chip chip-active", false: "chip"}[m.activityPeriod == p.id]).
			Text(p.label).OnClick(func(ctx app.Context, e app.Event) {
			m.activityPeriod = p.id
			m.activityOffset = 0
			m.dispatch("analysis")
		}))
	}
	body = append(body, app.Div().Class("chip-row").Body(periodButtons...))
	if m.activityPeriod != "all" {
		body = append(body, app.Div().Class("period-nav").Body(
			app.Button().ID("activityPrev").Attr("aria-label", "Poprzedni okres").Text("←").
				OnClick(func(ctx app.Context, e app.Event) { m.activityOffset--; m.dispatch("analysis") }),
			app.Span().Text(periodLabel),
			app.Button().ID("activityNext").Attr("aria-label", "Następny okres").Text("→").
				OnClick(func(ctx app.Context, e app.Event) { m.activityOffset++; m.dispatch("analysis") }),
		))
	}
	groups := exactActivityGroups(st, activityFrom, activityTo)
	query := strings.TrimSpace(journal.PLLower(m.activityQuery))
	rendered := 0
	for _, group := range groups {
		if query != "" && !strings.Contains(journal.PLLower(group.label), query) {
			continue
		}
		body = append(body, app.Details().Class("activity-group").Body(
			app.Summary().Text(group.label+" · "+durationText(group.totalMs)),
			app.Div().Body(m.exactActivityLinks(st, group, activityFrom, activityTo)...),
		))
		rendered++
	}
	if rendered == 0 {
		body = append(body, app.P().Class("muted").Text("Brak opisanych wpisów w tym okresie. Wpisy bez notatki nie są grupowane jako aktywność."))
	}
	body = append(body, app.Hr(), app.P().Class("muted").Text("Zarządzanie klastrami i ich statystyki z całej historii:"))
	if len(res.Rows) == 0 {
		body = append(body, app.P().Class("muted").Text("Brak przypisanych klastrów."))
		return app.Section().ID("atlasActivitiesTab").Body(body...)
	}

	// Top-3 summary bars (overall, independent of the search filter).
	top := []app.UI{}
	for i, row := range res.Rows {
		if i >= 3 || row.AllocatedMs <= 0 {
			break
		}
		pct := 0.0
		if res.Rows[0].AllocatedMs > 0 {
			pct = row.AllocatedMs * 100 / res.Rows[0].AllocatedMs
		}
		top = append(top, app.Div().Class("top-row").Body(
			app.Span().Text(row.Cluster.Name+" · "+durationText(row.AllocatedMs)),
			app.Div().Class("top-track").Body(
				app.Span().Class("top-fill").Attr("style", fmt.Sprintf("width:%.0f%%", pct)),
			),
		))
	}
	if len(top) > 0 {
		body = append(body, app.Div().ID("activityTop").Body(top...))
	}

	byID := map[string]journal.ActivityRow{}
	for _, r := range res.Rows {
		byID[r.Cluster.ID] = r
	}
	if query != "" {
		for _, row := range res.Rows {
			if strings.Contains(row.SearchText, query) {
				body = append(body, m.activityRowUI(st, row, 0, res.Rows))
			}
		}
	} else {
		for _, row := range res.Rows {
			pid := ""
			if row.Cluster.ParentID != nil {
				pid = *row.Cluster.ParentID
			}
			if pid == "" {
				body = append(body, m.activityRowUI(st, row, 0, res.Rows))
			}
		}
		// Orphans whose parent is missing from the set still render flat.
		for _, row := range res.Rows {
			if row.Cluster.ParentID != nil && *row.Cluster.ParentID != "" {
				if _, inSet := byID[*row.Cluster.ParentID]; !inSet {
					body = append(body, m.activityRowUI(st, row, 0, res.Rows))
				}
			}
		}
	}

	if res.UnallocatedEntries > 0 {
		body = append(body, app.P().Class("muted unallocated").
			Text(fmt.Sprintf("Mieszane/bez podziału: %d wpisów · %s (nieprzypisane do aktywności)",
				res.UnallocatedEntries, durationText(res.UnallocatedMs))))
	}
	return app.Section().ID("atlasActivitiesTab").Body(body...)
}

// Desktop keeps its original cluster-based tab; exact-label groups are
// intentionally part of the redesigned phone reading view only.
func (m *Model) atlasDesktopActivitiesTab() app.UI {
	st := m.state()
	res := journal.ActivityStats(st)
	body := []app.UI{
		app.P().Class("tab-question").Text("Na co przeznaczam czas?"),
		labeledInput("Szukaj aktywności ", app.Input().Type("search").ID("activitySearch").Value(m.activityQuery).
			OnInput(func(ctx app.Context, e app.Event) {
				m.activityQuery = ctx.JSSrc().Get("value").String()
				m.dispatch("analysis")
			})),
	}
	if len(res.Rows) == 0 {
		body = append(body, app.P().Class("muted").Text("Brak aktywności. Najpierw przypisz wpisy do klastrów w sekcji administracyjnej poniżej."))
		return app.Section().ID("atlasActivitiesTab").Body(body...)
	}

	top := []app.UI{}
	for i, row := range res.Rows {
		if i >= 3 || row.AllocatedMs <= 0 {
			break
		}
		pct := 0.0
		if res.Rows[0].AllocatedMs > 0 {
			pct = row.AllocatedMs * 100 / res.Rows[0].AllocatedMs
		}
		top = append(top, app.Div().Class("top-row").Body(
			app.Span().Text(row.Cluster.Name+" · "+durationText(row.AllocatedMs)),
			app.Div().Class("top-track").Body(
				app.Span().Class("top-fill").Attr("style", fmt.Sprintf("width:%.0f%%", pct)),
			),
		))
	}
	if len(top) > 0 {
		body = append(body, app.Div().ID("activityTop").Body(top...))
	}

	query := strings.TrimSpace(journal.PLLower(m.activityQuery))
	byID := map[string]journal.ActivityRow{}
	for _, row := range res.Rows {
		byID[row.Cluster.ID] = row
	}
	if query != "" {
		for _, row := range res.Rows {
			if strings.Contains(row.SearchText, query) {
				body = append(body, m.activityRowUI(st, row, 0, res.Rows))
			}
		}
	} else {
		for _, row := range res.Rows {
			if row.Cluster.ParentID == nil || *row.Cluster.ParentID == "" {
				body = append(body, m.activityRowUI(st, row, 0, res.Rows))
			}
		}
		for _, row := range res.Rows {
			if row.Cluster.ParentID != nil && *row.Cluster.ParentID != "" {
				if _, inSet := byID[*row.Cluster.ParentID]; !inSet {
					body = append(body, m.activityRowUI(st, row, 0, res.Rows))
				}
			}
		}
	}
	if res.UnallocatedEntries > 0 {
		body = append(body, app.P().Class("muted unallocated").
			Text(fmt.Sprintf("Mieszane/bez podziału: %d wpisów · %s (nieprzypisane do aktywności)",
				res.UnallocatedEntries, durationText(res.UnallocatedMs))))
	}
	return app.Section().ID("atlasActivitiesTab").Body(body...)
}

type exactActivityGroup struct {
	label   string
	totalMs float64
	entries []journal.Entry
}

func exactActivityGroups(st journal.State, from, to float64) []exactActivityGroup {
	byLabel := map[string]*exactActivityGroup{}
	for _, entry := range st.Entries {
		label := entry.Note
		if entry.AI != nil && strings.TrimSpace(entry.AI.Title) != "" {
			label = entry.AI.Title
		}
		if strings.TrimSpace(label) == "" || entry.End <= entry.Start || entry.End <= from || entry.Start >= to {
			continue
		}
		if byLabel[label] == nil {
			byLabel[label] = &exactActivityGroup{label: label}
		}
		group := byLabel[label]
		lo, hi := maxEntryTime(entry.Start, from), minEntryTime(entry.End, to)
		if hi <= lo {
			continue
		}
		group.totalMs += hi - lo
		group.entries = append(group.entries, entry)
	}
	groups := make([]exactActivityGroup, 0, len(byLabel))
	for _, group := range byLabel {
		sort.Slice(group.entries, func(i, j int) bool { return group.entries[i].Start > group.entries[j].Start })
		groups = append(groups, *group)
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].totalMs == groups[j].totalMs {
			return groups[i].label < groups[j].label
		}
		return groups[i].totalMs > groups[j].totalMs
	})
	return groups
}

func (m *Model) exactActivityLinks(st journal.State, group exactActivityGroup, from, to float64) []app.UI {
	rows := []app.UI{}
	for _, entry := range group.entries {
		day, entryID := journal.DayKey(entry.Start, st.TimeZone), entry.ID
		lo, hi := maxEntryTime(entry.Start, from), minEntryTime(entry.End, to)
		rows = append(rows, app.Button().Class("history-link").
			Text(journal.FormatDate(entry.Start, m.zoneLoc())+" · "+durationText(hi-lo)).
			OnClick(func(ctx app.Context, ev app.Event) { m.jumpToDayEntry(day, entryID) }))
	}
	return rows
}

func (m *Model) overviewTopActivities(st journal.State, from, to float64) []app.UI {
	groups := exactActivityGroups(st, from, to)
	if len(groups) == 0 {
		return []app.UI{
			app.H3().Text("Najczęstsze opisane aktywności"),
			app.P().Class("muted").Text("Brak opisanych wpisów w tym okresie; nazwy nie są zgadywane."),
		}
	}
	rows := []app.UI{app.H3().Text("Najczęstsze opisane aktywności")}
	limit := 3
	if len(groups) < limit {
		limit = len(groups)
	}
	for _, group := range groups[:limit] {
		rows = append(rows, app.Details().Class("activity-group").Body(
			app.Summary().Text(group.label+" · "+durationText(group.totalMs)),
			app.Div().Body(m.exactActivityLinks(st, group, from, to)...),
		))
	}
	return rows
}

func (m *Model) activityBounds() (float64, float64) {
	if m.activityPeriod == "all" {
		return 0, 8.64e15
	}
	_, _, from, to := m.periodBounds(m.activityPeriod, m.activityOffset)
	return from, to
}

func (m *Model) activityRowUI(st journal.State, row journal.ActivityRow, depth int, all []journal.ActivityRow) app.UI {
	id := row.Cluster.ID
	expanded := m.expandedActivID == id
	sharePct := int(row.Share*100 + 0.5)
	head := app.Button().ID("activity-"+id).Class("activity-head").
		Attr("style", fmt.Sprintf("margin-inline-start:%dpx", depth*16)).
		Attr("aria-expanded", strconv.FormatBool(expanded)).
		Attr("aria-label", row.Cluster.Name).
		OnClick(func(ctx app.Context, e app.Event) {
			if m.expandedActivID == id {
				m.expandedActivID = ""
			} else {
				m.expandedActivID = id
			}
			m.dispatch("analysis")
		}).
		Body(
			app.Span().Attr("style", "color:"+row.Cluster.Color).Text("● "),
			app.Span().Text(row.Cluster.Name),
			app.Span().Class("muted").Text(" · "+durationText(row.AllocatedMs)+" · "+strconv.Itoa(sharePct)+"%"),
		)
	out := []app.UI{head}
	if expanded {
		out = append(out, m.activityDetail(st, row))
		for _, child := range all {
			if child.Cluster.ParentID != nil && *child.Cluster.ParentID == row.Cluster.ID {
				out = append(out, m.activityRowUI(st, child, depth+1, all))
			}
		}
	}
	return app.Div().Body(out...)
}

func (m *Model) activityDetail(st journal.State, row journal.ActivityRow) app.UI {
	id := row.Cluster.ID
	lastText := "—"
	if row.LastMs > 0 {
		lastText = journal.FormatDate(row.LastMs, m.zoneLoc())
	}
	grid := app.Div().Class("stat-grid").Body(
		app.Span().Text("Razem: "+durationText(row.AllocatedMs)),
		app.Span().Text(fmt.Sprintf("Pojedyncze sesje: %d", row.Singles)),
		app.Span().Text("Mediana: "+durationText(row.MedianMs)),
		app.Span().Text("Średnia: "+durationText(row.MeanMs)),
		app.Span().Text("Ostatnio: "+lastText),
		app.Span().Text(fmt.Sprintf("Wzmianki: %d", row.Occurrences)),
	)
	today := m.todayKey()
	from14, _ := journal.AddDays(today, -13)
	daily := journal.ActivityDailyMinutes(st, id, from14, 14)
	maxMin := 1.0
	bars := []app.UI{}
	for _, d := range daily {
		if d.Minutes > maxMin {
			maxMin = d.Minutes
		}
	}
	for _, d := range daily {
		pct := d.Minutes * 100 / maxMin
		star := ""
		if d.Achievement {
			star = "★"
		}
		bars = append(bars, app.Span().Class("mini-bar-wrap").Attr("title", d.Day+" · "+minutesText(int(d.Minutes+0.5))+star).Body(
			app.Span().Class("mini-bar").Attr("style", fmt.Sprintf("height:%.0f%%", pct)),
			app.Span().Class("mini-star").Text(star),
		))
	}
	from21, _ := journal.AddDays(today, -20)
	daily21 := journal.ActivityDailyMinutes(st, id, from21, 21)
	last7, prev7 := 0.0, 0.0
	for i, d := range daily21 {
		if i >= 14 {
			last7 += d.Minutes
		} else if i >= 7 {
			prev7 += d.Minutes
		}
	}
	delta := last7 - prev7
	deltaText := minutesText(int(delta + 0.5))
	if delta > 0 {
		deltaText = "+" + deltaText
	}
	history := journal.ActivityEntries(st, id)
	histRows := []app.UI{app.P().Text("Historia:")}
	shown := 0
	for _, e := range history {
		if shown >= 30 {
			break
		}
		shown++
		day := journal.DayKey(e.Start, st.TimeZone)
		entryID := e.ID
		title := m.entryDisplayTitle(st, e)
		if title == "" {
			title = "Bez notatki"
		}
		star := ""
		if e.AI != nil && e.AI.Achievement != nil {
			star = " ★"
		}
		histRows = append(histRows, app.Button().Class("history-link").
			Text(journal.FormatDate(e.Start, m.zoneLoc())+" · "+title+star+" · "+durationText(e.End-e.Start)).
			OnClick(func(ctx app.Context, ev app.Event) { m.jumpToDayEntry(day, entryID) }))
	}
	if len(history) > shown {
		histRows = append(histRows, app.P().Class("muted").Text(fmt.Sprintf("…i %d więcej", len(history)-shown)))
	}
	return app.Div().Class("activity-detail").Body(
		grid,
		app.Div().Class("mini-bars").Body(bars...),
		app.P().Text("Ostatnie 7 dni vs poprzednie 7: "+deltaText),
		app.Div().Body(histRows...),
	)
}
