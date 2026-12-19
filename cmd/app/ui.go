package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	app "github.com/maxence-charriere/go-app/v11/pkg/app"

	"dziennik-interwalow-go/internal/journal"
)

// UI components for the main screen. Every component renders exactly one
// root element (go-app has no Fragment), so Root assembles the DOM order
// of index.html from single-element components and Hidden flags instead
// of conditional mounts — matching the JS show/hide model.

// Root is the "/" page component.
type Root struct {
	app.Compo
	M *Model
}

func (r *Root) OnMount(ctx app.Context) {
	if r.M == nil {
		r.M = NewModel()
	}
	r.M.regCtx("root", ctx)
	if !app.IsClient {
		return
	}
	r.M.Load()
	ctx.Dispatch(func(app.Context) {})
}

func (r *Root) Render() app.UI {
	if r.M == nil {
		r.M = NewModel()
	}
	m := r.M
	// go-app renders exactly one root element into <body> (there is no
	// Fragment and HTMLBody carries no children), so the dialogs live at
	// the end of <main> instead of as body siblings; as top-layer dialogs
	// this is invisible to users, CSS and tests. The "desktop" body class
	// is toggled through the interop layer on load.
	return app.Main().Body(
		&HeaderC{M: m},
		&StorageErrorC{M: m},
		&AppUpdateC{M: m},
		&AtlasC{M: m},
		&TimerC{M: m},
		&EditorC{M: m},
		&MessageC{M: m},
		&ReminderC{M: m},
		&HistoryC{M: m},
		&BackupPanelC{M: m},
		&ActionsC{M: m},
		&ReviewC{M: m},
		&SessionViewC{M: m},
		&AnalysisC{M: m},
		&ConfirmDialogC{M: m},
	)
}

// comp is shared embedding boilerplate for the leaf components.
type comp struct {
	app.Compo
	M *Model
}

func (c *comp) mount(ctx app.Context, name string) { c.M.regCtx(name, ctx) }

// --- header ----------------------------------------------------------------------

type HeaderC struct{ comp }

func (c *HeaderC) OnMount(ctx app.Context) { c.mount(ctx, "header") }

func (c *HeaderC) Render() app.UI {
	m := c.M
	return app.Header().Body(
		app.H1().Text("Dziennik interwałów"),
		app.Button().ID("openAnalysis").Disabled(m.broken()).Text("Atlas dnia").
			OnClick(func(ctx app.Context, e app.Event) { m.openAnalysis() }),
	)
}

// --- storage error -----------------------------------------------------------------

type StorageErrorC struct{ comp }

func (c *StorageErrorC) OnMount(ctx app.Context) { c.mount(ctx, "storageError") }

func (c *StorageErrorC) Render() app.UI {
	m := c.M
	return app.Div().ID("storageError").Class("card").Role("alert").
		Hidden(!m.showStorageError).Text(m.storageError)
}

// --- app update banner --------------------------------------------------------------

type AppUpdateC struct{ comp }

func (c *AppUpdateC) OnMount(ctx app.Context) { c.mount(ctx, "appUpdate") }

func (c *AppUpdateC) Render() app.UI {
	m := c.M
	return app.Div().ID("appUpdate").Class("card").Hidden(!m.updateWaiting).Body(
		app.P().Role("status").Text("Nowa wersja gotowa. Zapisz lub skopiuj rozpoczęty import przed aktualizacją."),
		app.Button().ID("applyUpdate").Disabled(m.updateRequested).Text("Zaktualizuj").
			OnClick(func(ctx app.Context, e app.Event) { m.applyUpdateClick() }),
	)
}

// --- atlas (desktop) -----------------------------------------------------------------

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

// --- measurement ----------------------------------------------------------------------

type TimerC struct{ comp }

func (c *TimerC) OnMount(ctx app.Context) {
	c.mount(ctx, "timer")
	c.M.kickTick(ctx)
}

func (c *TimerC) Render() app.UI {
	m := c.M
	st := m.state()
	running := !m.desktop && st.Current != nil
	timerText := "00:00"
	if running {
		timerText = journal.FormatDuration(m.now() - st.Current.Start)
	}
	return app.Section().Class("measurement").Aria("label", "Pomiar czasu").Body(
		app.Div().Body(
			app.Div().ID("runState").Class("run-state").Hidden(!running).Text("Trwa"),
			app.Div().ID("timer").Class("timer").Aria("label", "Czas bieżącego interwału").Text(timerText),
		),
	)
}

// --- editor ------------------------------------------------------------------------------

type EditorC struct{ comp }

func (c *EditorC) OnMount(ctx app.Context) { c.mount(ctx, "editor") }

func (c *EditorC) Render() app.UI {
	m := c.M
	entry, has := m.editedEntry()
	show := has && !m.desktop
	timeText := ""
	if has {
		timeText = spanEntry(entry, localLoc())
	}
	return app.Section().ID("editor").Class("card").Hidden(!show).Aria("labelledby", "editorTitle").Body(
		app.H2().ID("editorTitle").Text("Zamknięty interwał"),
		app.Div().ID("editorTime").Class("muted").Text(timeText),
		app.Label().Class("field-label").For("note").Text("Co robiłem?"),
		app.Textarea().ID("note").Aria("describedby", "noteHint").Disabled(m.broken()).
			Text(m.editorNote).
			OnInput(func(ctx app.Context, e app.Event) {
				id := ""
				if ed := m.state().Editor; ed != nil {
					id = *ed
				}
				value := ctx.JSSrc().Get("value").String()
				m.editorInput(id, value, performanceNow())
			}),
		app.Small().ID("noteHint").Text("Zapisuje się podczas pisania."),
		app.Div().Class("row", "editor-actions").Body(
			app.Button().ID("done").Disabled(m.broken()).Text("Gotowe").
				OnClick(func(ctx app.Context, e app.Event) { m.doneClick() }),
			app.Button().ID("delete").Disabled(m.broken()).Text("Usuń wpis").
				OnClick(func(ctx app.Context, e app.Event) { m.deleteClick() }),
		),
	)
}

// --- message --------------------------------------------------------------------------------

type MessageC struct{ comp }

func (c *MessageC) OnMount(ctx app.Context) { c.mount(ctx, "message") }

func (c *MessageC) Render() app.UI {
	return app.P().ID("message").Class("muted").Role("status").Aria("live", "polite").Text(c.M.message)
}

// --- backup reminder ------------------------------------------------------------------------

type ReminderC struct{ comp }

func (c *ReminderC) OnMount(ctx app.Context) { c.mount(ctx, "reminder") }

func (c *ReminderC) Render() app.UI {
	m := c.M
	return app.A().ID("backupReminder").Href("#downloadFile").
		Hidden(m.reminderHidden(m.now())).Text(m.reminderText()).
		OnClick(func(ctx app.Context, e app.Event) {
			e.PreventDefault()
			m.backupPanelOpen = true
			m.dispatch("backup")
			focusByID("downloadFile", true)
			scrollIntoViewByID("downloadFile", "nearest")
		})
}

// --- actions (measure button) -----------------------------------------------------------------

type ActionsC struct{ comp }

func (c *ActionsC) OnMount(ctx app.Context) { c.mount(ctx, "actions") }

func (c *ActionsC) Render() app.UI {
	m := c.M
	st := m.state()
	label := "Start"
	if !m.desktop && st.Current != nil {
		label = "Koniec interwału"
	}
	return app.Div().Class("actions").Body(
		app.Button().ID("measure").Disabled(m.broken() || m.desktop).Hidden(m.desktop).Text(label).
			OnClick(func(ctx app.Context, e app.Event) { m.measureClick() }),
	)
}

// --- history -------------------------------------------------------------------------------------

type HistoryC struct{ comp }

func (c *HistoryC) OnMount(ctx app.Context) { c.mount(ctx, "history") }

func (c *HistoryC) Render() app.UI {
	m := c.M
	st := m.state()
	loc := localLoc()
	now := m.now()

	var visibleEntries []journal.Entry
	var visibleCurrent *journal.Running
	if m.desktop {
		query := strings.TrimSpace(journal.PLLower(m.searchQuery))
		for _, e := range st.Entries {
			if strings.Contains(journal.PLLower(e.Note+" "+e.Tag), query) {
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

	children := []app.UI{}
	var newer *float64
	for _, day := range days {
		if newer != nil && journal.MidnightMS(day.Key, loc, 1) < *newer {
			first := journal.MidnightMS(day.Key, loc, 1)
			last := journal.MidnightMS(*newer, loc, -1)
			rng := journal.FormatDayLabel(first, loc)
			if first != last {
				rng += " – " + journal.FormatDayLabel(last, loc)
			}
			children = append(children, app.P().Class("gap").Text(rng+" · brak zapisów"))
		}
		nk := day.Key
		newer = &nk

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

func findCluster(st journal.State, id string) *journal.Cluster {
	for i := range st.Collections.Clusters {
		if st.Collections.Clusters[i].ID == id {
			c := st.Collections.Clusters[i]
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
	if !part.Running {
		if a := m.currentAssignmentFor(entry); a != nil && a.Kind == "single" && len(a.ClusterIDs) > 0 {
			if cl := findCluster(st, a.ClusterIDs[0]); cl != nil {
				children = append(children, app.Span().Class("entry-meta").Text(cl.Name))
				rowStyle = "border-inline-start:5px solid " + cl.Color
			}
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

	if !part.Running && (entry.Note != entry.Tag || entry.Tag == "") {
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
