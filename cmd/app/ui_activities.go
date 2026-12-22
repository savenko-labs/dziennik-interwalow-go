package main

import (
	"fmt"
	"strconv"
	"strings"

	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// --- Aktywności tab ------------------------------------------------------------------

func (m *Model) atlasActivitiesTab() app.UI {
	m.ensureTabDefaults()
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

	query := strings.TrimSpace(journal.PLLower(m.activityQuery))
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
