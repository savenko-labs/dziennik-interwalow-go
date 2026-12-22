package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// History: desktop Atlas landing/search and grouped day history.

type AtlasC struct{ comp }

func (c *AtlasC) OnMount(ctx app.Context) { c.mount(ctx, "atlas") }

func (c *AtlasC) Render() app.UI {
	m := c.M
	st := m.state()
	loc := localLoc()

	snapshotText := ""
	if snap := snapshotOf(st); snap != nil {
		if snap.Current != nil {
			snapshotText = "W chwili eksportu trwał interwał rozpoczęty " +
				journal.FormatDateTimePL(snap.Current.Start, loc) + "."
		} else {
			snapshotText = "W chwili eksportu brak bieżącego interwału."
		}
	}
	lastImportText := "Brak trwałego importu."
	if st.LocalTransfer != nil && st.LocalTransfer.LastImportAt != nil {
		lastImportText = "Ostatni import: " + journal.FormatDateTimePL(*st.LocalTransfer.LastImportAt, loc)
	}

	return app.Section().ID("atlas").Hidden(!m.desktop).Body(
		app.Nav().Aria("label", "Atlas").Body(
			app.A().Href("#atlas").Text("Atlas"),
			app.Text(" "),
			app.A().Href("#history").Text("Historia"),
			app.Text(" "),
			app.A().ID("dataLink").Href("#backupPanel").Text("Transfer").
				OnClick(func(ctx app.Context, e app.Event) {
					m.backupPanelOpen = true
					m.dispatch("backup")
				}),
		),
		app.Div().Class("card").Body(
			app.H2().Text("Atlas"),
			app.P().ID("atlasCount").Text(fmt.Sprintf("Zapisane interwały: %d", len(st.Entries))),
			app.P().ID("snapshot").Text(snapshotText),
			app.Label().For("searchHistory").Text("Szukaj w historii"),
			app.Input().Type("search").ID("searchHistory").Value(m.searchQuery).
				OnInput(func(ctx app.Context, e app.Event) {
					m.searchQuery = ctx.JSSrc().Get("value").String()
					m.dispatch("history")
				}),
		),
		app.Aside().Body(app.P().ID("lastImport").Text(lastImportText)),
	)
}

// --- history --------------------------------------------------------------------------

type HistoryC struct{ comp }

func (c *HistoryC) OnMount(ctx app.Context) { c.mount(ctx, "history") }

func (c *HistoryC) Render() app.UI {
	m := c.M
	st := m.state()
	loc := localLoc()
	now := m.now()

	vd := visibleHistoryDays(st, m.desktop, m.searchQuery, now, loc)
	days := vd.days
	firstKey := vd.firstKey
	earliest := vd.earliest
	today := vd.today
	defaultDay := vd.defaultDay

	children := []app.UI{}
	var newer *float64
	for _, day := range days {
		if text, show := dayGapText(newer, day.Key, loc); show {
			children = append(children, app.P().Class("gap").Text(text))
		}
		nk := day.Key
		newer = &nk

		notes := dayNotes(day, firstKey, earliest, today, loc)

		label := journal.FormatDayLabel(day.Key, loc)
		if day.Key == today {
			label = "Dzisiaj · " + label
		}
		lineChildren := []app.UI{app.Span().Text(label)}
		if len(notes) > 0 {
			lineChildren = append(lineChildren, app.Span().Class("day-note").Text(strings.Join(notes, " · ")))
		}

		open := false
		if v, ok := m.dayOpen[day.Key]; ok {
			open = v
		} else if defaultDay != nil && day.Key == *defaultDay {
			open = true
		}
		key := day.Key

		details := app.Details().Class("history-day").Attr("data-day", strconv.FormatInt(int64(key), 10)).
			Open(open).
			OnToggle(func(ctx app.Context, e app.Event) {
				isOpen := ctx.JSSrc().Get("open").Bool()
				m.dayOpen[key] = isOpen
				if isOpen {
					m.dispatch("history")
				}
			})
		summary := app.Summary().Body(app.Span().Class("day-line").Body(lineChildren...))
		var body []app.UI
		body = append(body, summary)
		if open {
			body = append(body, m.dayContents(day, now))
		}
		details = details.Body(body...)
		children = append(children, details)
	}

	return app.Section().ID("history").Aria("label", "Historia interwałów").Body(
		app.P().ID("empty").Class("muted").Hidden(len(days) > 0).Text("Brak zapisanych interwałów."),
		app.Div().ID("entries").Body(children...),
	)
}

// historyDays is the pure view-model behind HistoryC.Render: the visible
// day groups plus the anchors the day notes and open/closed defaults use.
type historyDays struct {
	days       []journal.DayGroup
	firstKey   *float64
	earliest   *float64
	today      float64
	defaultDay *float64
}

// visibleHistoryDays filters entries on desktop by the search query (phone
// shows everything), groups them by day, and derives the first recorded
// day, its earliest part start, today, and the initially open day.
func visibleHistoryDays(st journal.State, desktop bool, searchQuery string, now float64, loc *time.Location) historyDays {
	var visibleEntries []journal.Entry
	var visibleCurrent *journal.Running
	if desktop {
		query := strings.TrimSpace(journal.PLLower(searchQuery))
		for _, e := range st.Entries {
			if strings.Contains(journal.PLLower(e.Note+" "+e.Tag+" "+journal.AITitle(e)), query) {
				visibleEntries = append(visibleEntries, e)
			}
		}
	} else {
		visibleEntries = st.Entries
		visibleCurrent = st.Current
	}
	days := journal.GroupDays(visibleEntries, visibleCurrent, now, loc)
	fullDays := journal.GroupDays(st.Entries, st.Current, now, loc)

	var firstKey *float64
	var earliest *float64
	if len(fullDays) > 0 {
		fd := fullDays[len(fullDays)-1]
		k := fd.Key
		firstKey = &k
		for _, p := range fd.Parts {
			if earliest == nil || p.Start < *earliest {
				v := p.Start
				earliest = &v
			}
		}
	}
	today := journal.MidnightMS(now, loc, 0)
	var defaultDay *float64
	for _, d := range days {
		if d.Key == today {
			k := today
			defaultDay = &k
			break
		}
	}
	if defaultDay == nil && len(days) > 0 {
		k := days[0].Key
		defaultDay = &k
	}
	return historyDays{days: days, firstKey: firstKey, earliest: earliest, today: today, defaultDay: defaultDay}
}

// dayGapText renders the "brak zapisów" range between the day after dayKey
// and the day before newer, when those days are not consecutive.
func dayGapText(newer *float64, dayKey float64, loc *time.Location) (string, bool) {
	if newer == nil || journal.MidnightMS(dayKey, loc, 1) >= *newer {
		return "", false
	}
	first := journal.MidnightMS(dayKey, loc, 1)
	last := journal.MidnightMS(*newer, loc, -1)
	rng := journal.FormatDayLabel(first, loc)
	if first != last {
		rng += " – " + journal.FormatDayLabel(last, loc)
	}
	return rng + " · brak zapisów", true
}

// dayNotes builds the muted notes on a day summary line: first-day markers,
// the live marker for today, and coverage for past non-first days.
func dayNotes(day journal.DayGroup, firstKey, earliest *float64, today float64, loc *time.Location) []string {
	notes := []string{}
	isFirst := firstKey != nil && day.Key == *firstKey
	livePart := false
	for _, p := range day.Parts {
		if p.Live {
			livePart = true
		}
	}
	if isFirst {
		notes = append(notes, "początek zapisów")
	}
	if isFirst && earliest != nil && *earliest > day.Key {
		notes = append(notes, "od "+journal.FormatTime(*earliest, loc)[:5])
	}
	if day.Key == today && livePart {
		notes = append(notes, "w trakcie")
	}
	if !isFirst && day.Key != today && (journal.MidnightMS(day.Key, loc, 1)-day.Key)-day.Total > 60000 {
		notes = append(notes, "zapisano "+minutesText(int(math.Round(day.Total/60000))))
	}
	return notes
}

func (m *Model) dayContents(day journal.DayGroup, now float64) app.UI {
	parts := append([]journal.DayPart{}, day.Parts...)
	sort.SliceStable(parts, func(i, j int) bool {
		if parts[i].Start != parts[j].Start {
			return parts[i].Start > parts[j].Start
		}
		return parts[i].Stop > parts[j].Stop
	})
	rows := []app.UI{}
	for _, p := range parts {
		rows = append(rows, m.entryRow(p))
	}
	return app.Div().Class("day-entries").Body(rows...)
}

func findCluster(clusters []journal.Cluster, id string) *journal.Cluster {
	for i := range clusters {
		if clusters[i].ID == id {
			c := clusters[i]
			return &c
		}
	}
	return nil
}

// entryRow mirrors entryRow() in js/presentation.js.
func (m *Model) entryRow(part journal.DayPart) app.UI {
	st := m.state()
	loc := localLoc()
	entry := part.Entry

	children := []app.UI{}
	rowStyle := ""
	clusterName := ""
	if !part.Running {
		if a := m.currentAssignmentFor(entry); a != nil && a.Kind == "single" && len(a.ClusterIDs) > 0 {
			if cl := findCluster(st.Collections.Clusters, a.ClusterIDs[0]); cl != nil {
				clusterName = cl.Name
				rowStyle = "border-inline-start:5px solid " + cl.Color
			}
		}
		if w := journal.AIWorth(entry); w != "" {
			rowStyle = "border-inline-start:5px solid " + worthColors[w]
		}
	}

	until := journal.FormatTime(part.Stop, loc)[:5]
	if part.Live {
		until = "teraz"
	} else if part.Stop > part.Start && part.Stop == journal.MidnightMS(part.Start, loc, 1) {
		until = "24:00"
	}
	head := app.Span().Class("entry-head").Body(
		app.Span().Text(journal.FormatTime(part.Start, loc)[:5]+" – "+until),
		app.Strong().Text(journal.FormatDuration(part.Stop-part.Start)),
	)
	children = append(children, head)

	aiTitle := ""
	if !part.Running {
		aiTitle = journal.AITitle(entry)
	}
	displayTitle := aiTitle
	if displayTitle == "" {
		displayTitle = clusterName
	}
	if !part.Running && displayTitle != "" {
		children = append(children, app.Span().Class("entry-title").Text(displayTitle))
		if entry.Note != "" && entry.Note != displayTitle && entry.Note != entry.Tag {
			children = append(children, app.Span().Class("entry-note muted").Text(entry.Note))
		}
	} else if !part.Running && (entry.Note != entry.Tag || entry.Tag == "") {
		cls := "entry-note"
		text := entry.Note
		if text == "" {
			cls = "entry-note muted"
			if m.desktop {
				text = "Bez notatki"
			} else {
				text = "Dotknij, aby dodać notatkę"
			}
		}
		children = append(children, app.Span().Class(cls).Text(text))
	}

	meta := []app.UI{}
	if part.Running {
		meta = append(meta, app.Span().Class("run-state").Text("Trwa"))
	} else if entry.Tag != "" {
		meta = append(meta, app.Span().Class("tag").Text(entry.Tag))
	}
	if part.Start > entry.Start {
		meta = append(meta, app.Span().Text("od wczoraj"))
	}
	if part.Stop < part.End || (part.Running && !part.Live) {
		meta = append(meta, app.Span().Text("ciąg dalszy jutro"))
	}
	if part.Running || part.End-entry.Start >= longIntervalMs {
		meta = append(meta, app.Span().Hidden(part.End-entry.Start < longIntervalMs).Text("długi interwał"))
	}
	if !part.Running && entry.AI != nil {
		if entry.AI.Achievement != nil {
			meta = append(meta, app.Span().Class("badge-star").Text("★ "+starText(entry.AI.Achievement.Stars)))
		}
		if entry.AI.Mixed {
			meta = append(meta, app.Span().Class("badge-mixed").Text("mieszane"))
		}
	}
	if len(meta) > 0 {
		children = append(children, app.Span().Class("entry-meta").Body(meta...))
	}

	if part.Running || m.desktop {
		el := app.Div().Class("entry")
		if !part.Running {
			el = el.Attr("data-source-id", entry.ID)
		}
		if rowStyle != "" {
			el = el.Attr("style", rowStyle)
		}
		return el.Body(children...)
	}

	isEditor := st.Editor != nil && *st.Editor == entry.ID
	btn := app.Button().Class("entry").Type("button").
		Attr("data-id", entry.ID).
		Attr("data-source-id", entry.ID).
		Disabled(m.broken()).
		Aria("aria-current", strconv.FormatBool(isEditor)).
		OnClick(func(ctx app.Context, e app.Event) { m.openEditor(entry.ID) })
	if rowStyle != "" {
		btn = btn.Attr("style", rowStyle)
	}
	return btn.Body(children...)
}

func minutesText(minutes int) string {
	if minutes < 60 {
		return fmt.Sprintf("%d min", minutes)
	}
	return fmt.Sprintf("%d godz. %02d min", minutes/60, minutes%60)
}
