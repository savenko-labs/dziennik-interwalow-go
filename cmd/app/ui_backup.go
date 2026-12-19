package main

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	app "github.com/maxence-charriere/go-app/v11/pkg/app"

	"dziennik-interwalow-go/internal/journal"
)

// Backup panel, import review and desktop session view components
// (index.html #backupPanel / #review / #sessionView, js/transfer-ui.js).

type BackupPanelC struct{ comp }

func (c *BackupPanelC) OnMount(ctx app.Context) { c.mount(ctx, "backup") }

func toggleSync(dst *bool) app.EventHandler {
	return func(ctx app.Context, e app.Event) {
		*dst = ctx.JSSrc().Get("open").Bool()
	}
}

func (c *BackupPanelC) Render() app.UI {
	m := c.M
	broken := m.broken()
	future := m.futureData()

	return app.Details().ID("backupPanel").Class("card").Open(m.backupPanelOpen).
		OnToggle(toggleSync(&m.backupPanelOpen)).
		Body(
			app.Summary().Text("Ustawienia i dane"),
			app.P().Class("field-label").Text("Kopia zapasowa"),
			app.Label().Class("field-label").For("exportRange").Text("Zakres pobieranego JSON-a"),
			app.Select().ID("exportRange").Disabled(future).
				OnChange(func(ctx app.Context, e app.Event) {
					m.exportRangeChanged(ctx.JSSrc().Get("value").String())
				}).
				Body(
					app.Option().Value("all").Selected(m.exportRange == "all").Text("Cała historia — pełna kopia do odtworzenia"),
					app.Option().Value("since").Selected(m.exportRange == "since").Text(m.sinceOptionLabel()),
					app.Option().Value("day").Selected(m.exportRange == "day").Text(m.dayOptionLabel()),
				),
			app.P().ID("exportRangeHint").Class("muted", "backup-hint").Text(m.rangeHintText()),
			app.Label().Class("check").For("exportLogs").Body(
				app.Input().Type("checkbox").ID("exportLogs").Checked(m.exportLogs).Disabled(future).
					OnChange(func(ctx app.Context, e app.Event) {
						m.exportLogsChanged(ctx.JSSrc().Get("checked").Bool())
					}),
				app.Span().Text("Dołącz logi techniczne (events)"),
			),
			app.P().Class("muted", "backup-hint").Text("Domyślnie logi są pomijane. Włącz je tylko wtedy, gdy chcesz zachować techniczny zapis użycia aplikacji."),
			app.Button().ID("downloadFile").Class("backup-primary").Disabled(broken && !future).Text("Pobierz JSON").
				OnClick(func(ctx app.Context, e app.Event) { m.exportJSON() }),
			app.P().ID("backupStatus").Role("status").Aria("live", "polite").Text(m.backupStatus),
			app.Details().ID("manualBackup").Open(m.manualOpen).OnToggle(toggleSync(&m.manualOpen)).Body(
				app.Summary().Text("Gdy pobranie pliku nie zadziałało — skopiuj kopię ręcznie"),
				app.Label().Class("field-label").For("backupJson").Text("Kopia do ręcznego skopiowania"),
				app.Textarea().ID("backupJson").ReadOnly(true).Spellcheck(false).Wrap("off").Text(m.backupText),
				app.Button().ID("backupSaved").Hidden(!m.backupSavedVisible).Text("Potwierdzam zapisanie kopii").
					OnClick(func(ctx app.Context, e app.Event) { m.backupSavedClick() }),
			),
			app.P().ID("lastBackupStatus").Class("muted").Text(m.lastBackupTextAt(m.now())),
			app.Details().ID("restorePanel").Hidden(broken).Open(m.restorePanelOpen).
				OnToggle(toggleSync(&m.restorePanelOpen)).Body(
				app.Summary().Text("Przywróć z kopii"),
				app.Label().Class("field-label").For("importFile").Text("Wybierz plik JSON lub TXT albo przeciągnij go do okna"),
				app.Input().Type("file").ID("importFile").Accept(".json,application/json,.txt,text/plain").
					OnChange(func(ctx app.Context, e app.Event) { m.importFileChanged() }),
				app.Label().Class("field-label").For("importJson").Text("Wklej kopię JSON"),
				app.Textarea().ID("importJson").Spellcheck(false).Disabled(broken).Text(m.importText).
					OnInput(func(ctx app.Context, e app.Event) {
						m.importText = ctx.JSSrc().Get("value").String()
					}),
				app.Button().ID("importBackup").Disabled(broken).Text("Sprawdź kopię").
					OnClick(func(ctx app.Context, e app.Event) { m.importPasteClick() }),
				app.P().ID("importStatus").Role("status").Aria("live", "polite").Text(m.importStatus),
			),
			app.P().ID("persistenceStatus").Class("muted").Role("status").Text(m.persistenceText),
			app.P().Class("muted").Body(
				app.Text("Wersja aplikacji "),
				app.Span().ID("appRelease").Text(releaseVersion()),
			),
			app.Button().ID("clear").Disabled(future).Text("Wyczyść wszystko").
				OnClick(func(ctx app.Context, e app.Event) { m.clearClick() }),
		)
}

// --- import review -------------------------------------------------------------------

type ReviewC struct{ comp }

func (c *ReviewC) OnMount(ctx app.Context) { c.mount(ctx, "review") }

func (c *ReviewC) Render() app.UI {
	m := c.M
	diffs := []app.UI{}
	if m.reviewPacket != nil && m.reviewPlan != nil && m.reviewOpen {
		diffs = m.reviewDifferences()
	}
	return app.Section().ID("review").Class("card").Hidden(!m.reviewOpen).Aria("labelledby", "reviewTitle").Body(
		app.H2().ID("reviewTitle").TabIndex(-1).Text("Podgląd importu"),
		app.P().ID("reviewSummary").Text(m.reviewSummary),
		app.Div().ID("differences").Body(diffs...),
		app.Label().ID("recoverLabel").Hidden(m.recoverHidden()).Body(
			app.Input().Type("checkbox").ID("recover").Checked(m.reviewRecover).
				OnChange(func(ctx app.Context, e app.Event) {
					m.reviewRecover = ctx.JSSrc().Get("checked").Bool()
				}),
			app.Text(" Odtwórz także stan pomiaru i ustawienia telefonu"),
		),
		app.Div().Class("row").Body(
			app.Button().ID("persistImport").Disabled(m.persistDisabled()).Text("Zapisz w dzienniku").
				OnClick(func(ctx app.Context, e app.Event) { m.persistImport() }),
			app.Button().ID("sessionOpen").Hidden(m.sessionOpenHidden()).Text("Otwórz na tę sesję").
				OnClick(func(ctx app.Context, e app.Event) { m.openSession() }),
			app.Button().ID("cancelReview").Text("Anuluj").
				OnClick(func(ctx app.Context, e app.Event) { m.cancelReview() }),
		),
	)
}

func compactJSON(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(buf.String(), "\n")
}

func orEmpty(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

var entryKnownKeys = map[string]bool{
	"id": true, "start": true, "end": true, "tag": true, "note": true, "blocked": true,
}

func entryConflictDetail(e journal.Entry) string {
	blocked := "nie"
	if e.Blocked {
		blocked = "tak"
	}
	s := strings.Join([]string{
		spanEntry(e, localLoc()),
		orEmpty(e.Note, "Bez notatki"),
		"Tag: " + orEmpty(e.Tag, "brak"),
		"Blokada: " + blocked,
	}, "\n")
	generic := journal.GenericFromEntry(e)
	extra := map[string]any{}
	for k, v := range generic {
		if !entryKnownKeys[k] {
			extra[k] = v
		}
	}
	if len(extra) > 0 {
		s += "\n" + compactJSON(extra)
	}
	return s
}

type conflictView struct {
	key            string
	legend         string
	localDetail    string
	incomingDetail string
	localTitle     string
	incomingTitle  string
}

func (m *Model) reviewDifferences() []app.UI {
	plan := m.reviewPlan
	packet := m.reviewPacket
	st := m.state()
	diffs := []app.UI{}

	if packet.DecisionsOnly && !plan.Repeated {
		dict := map[string]string{}
		for _, c := range packet.Incoming.Collections.Clusters {
			dict[c.ID] = c.Name
		}
		notes := map[string]string{}
		for _, e := range st.Entries {
			notes[e.ID] = e.Note
		}
		byID := map[string]journal.Assignment{}
		for _, a := range packet.Incoming.Collections.Classifications {
			byID[a.ID] = a
		}
		for _, ch := range plan.CollectionChanges {
			if ch.Name != "classifications" {
				continue
			}
			row, ok := byID[ch.RowID]
			if !ok {
				continue
			}
			names := []string{}
			for _, cid := range row.ClusterIDs {
				names = append(names, orEmpty(dict[cid], cid))
			}
			joined := strings.Join(names, " + ")
			if joined == "" {
				joined = "Bez przypisania"
			}
			who := orEmpty(notes[row.ID], row.ID)
			diffs = append(diffs, app.P().Text(who+" → "+joined))
		}
	}

	views := []conflictView{}
	for _, c := range plan.Conflicts {
		views = append(views, conflictView{
			key:            c.Local.ID,
			legend:         "Wpis · " + c.Local.ID,
			localDetail:    entryConflictDetail(c.Local),
			incomingDetail: entryConflictDetail(c.Incoming),
			localTitle:     compactJSON(journal.GenericFromEntry(c.Local)),
			incomingTitle:  compactJSON(journal.GenericFromEntry(c.Incoming)),
		})
	}
	for _, c := range plan.CollectionConflicts {
		views = append(views, conflictView{
			key:            c.Key(),
			legend:         c.Name + " · " + c.RowID,
			localDetail:    marshalPretty(c.LocalObj),
			incomingDetail: marshalPretty(c.IncomingObj),
			localTitle:     c.LocalJSON,
			incomingTitle:  c.IncomingJSON,
		})
	}

	for i, v := range views {
		name := "difference-" + strconv.Itoa(i)
		side := func(sideID, title, detail, detailTitle string) app.UI {
			choice := m.reviewChoices[v.key]
			return app.Label().Body(
				app.Input().Type("radio").Name(name).Checked(choice == sideID).
					OnChange(func(ctx app.Context, e app.Event) {
						m.reviewChoices[v.key] = sideID
						m.dispatch("review")
					}),
				app.Text(title),
				app.Pre().Title(detailTitle).Text(detail),
			)
		}
		diffs = append(diffs, app.FieldSet().Body(
			app.Legend().Text(v.legend),
			side("local", "Na urządzeniu", v.localDetail, v.localTitle),
			side("incoming", "Z pliku", v.incomingDetail, v.incomingTitle),
		))
	}
	return diffs
}

// --- session view ---------------------------------------------------------------------

type SessionViewC struct{ comp }

func (c *SessionViewC) OnMount(ctx app.Context) { c.mount(ctx, "session") }

func (c *SessionViewC) Render() app.UI {
	m := c.M
	cards := []app.UI{}
	if m.sessionPacket != nil {
		alt := map[string]bool{}
		if plan, err := journal.PlanImport(m.state(), *m.sessionPacket); err == nil {
			for _, cf := range plan.Conflicts {
				alt[cf.Local.ID] = true
			}
		}
		for i, inc := range m.sessionPacket.Incoming.Entries {
			version := inc
			if i < len(m.sessionVersions) {
				version = m.sessionVersions[i]
			}
			noteParts := []string{}
			if version.Note != "" {
				noteParts = append(noteParts, version.Note)
			}
			if version.Tag != "" {
				noteParts = append(noteParts, version.Tag)
			}
			children := []app.UI{
				app.Text(spanEntry(version, localLoc())),
				app.P().Class("entry-note").Text(strings.Join(noteParts, " · ")),
			}
			if alt[inc.ID] {
				choice := m.sessionChoices[inc.ID]
				if choice == "" {
					choice = "incoming"
				}
				idx := i
				children = append(children, app.Select().Aria("label", "Wersja wpisu "+inc.ID).
					OnChange(func(ctx app.Context, e app.Event) {
						m.sessionSetChoice(idx, ctx.JSSrc().Get("value").String())
					}).
					Body(
						app.Option().Value("incoming").Selected(choice == "incoming").Text("Z pliku"),
						app.Option().Value("local").Selected(choice == "local").Text("Na urządzeniu"),
					))
			}
			cards = append(cards, app.Article().Class("entry").Body(children...))
		}
	}
	return app.Dialog().ID("sessionView").Aria("labelledby", "sessionTitle").
		On("close", func(ctx app.Context, e app.Event) { m.sessionClosed() }).
		On("cancel", func(ctx app.Context, e app.Event) { m.sessionEscaped() }).
		Body(
			app.H2().ID("sessionTitle").Text("Historia na tę sesję"),
			app.P().ID("sessionSummary").Text(m.sessionSummary),
			app.Div().ID("sessionEntries").Body(cards...),
			app.Div().Class("row").Body(
				app.Button().ID("sessionExport").Text("Pobierz kopię").
					OnClick(func(ctx app.Context, e app.Event) { m.sessionExport() }),
				app.Button().ID("sessionPersist").Text("Przejdź do importu").
					OnClick(func(ctx app.Context, e app.Event) { m.sessionPersist() }),
				app.Button().ID("sessionClose").Text("Zamknij").
					OnClick(func(ctx app.Context, e app.Event) { m.sessionCloseClick() }),
			),
		)
}
