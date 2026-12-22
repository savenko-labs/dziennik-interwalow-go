package main

import app "github.com/maxence-charriere/go-app/v11/pkg/app"

// Empty-app welcome screen (phone only): shown on a loaded, intact,
// completely empty journal. Starting a measurement or confirming an
// import makes the state non-empty, so the condition turns false on
// its own and the normal main screen renders; no flag is kept.
func (m *Model) welcomeVisible() bool {
	if !m.loaded || m.desktop {
		return false
	}
	if m.broken() && m.futureData() {
		return false
	}
	if m.broken() {
		return true
	}
	st := m.state()
	return len(st.Entries) == 0 && st.Current == nil && st.Session == nil
}

// brokenWelcome is the unreadable-data variant of the welcome screen:
// broken storage without newer-schema (future) data, on phone. Future
// data and desktop keep the main screen.
func (m *Model) brokenWelcome() bool { return !m.desktop && m.broken() && !m.futureData() }

// --- welcome -----------------------------------------------------------------------

type WelcomeC struct{ comp }

func (c *WelcomeC) OnMount(ctx app.Context) { c.mount(ctx, "welcome") }

func (c *WelcomeC) Render() app.UI {
	m := c.M
	var children []app.UI
	if m.brokenWelcome() {
		children = []app.UI{
			app.H2().ID("welcomeTitle").Text("Nie można odczytać zapisanych danych"),
			app.P().Text("Zapisane dane istnieją w aplikacji, ale są uszkodzone i ta wersja nie potrafi ich odczytać. " +
				"Aplikacja ich nie nadpisała. Spróbuj przeładować stronę; jeśli to nie pomoże, " +
				"możesz pobrać zapisane dane albo świadomie wyczyścić wszystko i zacząć od nowa."),
			app.Button().ID("downloadRaw").Class("welcome-action").Type("button").
				OnClick(func(ctx app.Context, e app.Event) { m.downloadRawRecord() }).
				Body(
					app.Span().Text("Pobierz zapisane dane"),
					app.Span().Class("welcome-sub").Text("Surowy zapis z przeglądarki, słowo w słowo"),
				),
			// Reuses the panel's #clear id: the welcome branch and the
			// main branch (which renders the backup panel) never render
			// together, so there is never a duplicate.
			app.Button().ID("clear").Class("welcome-action").Type("button").Text("Wyczyść wszystko").
				OnClick(func(ctx app.Context, e app.Event) { m.clearClick() }),
		}
	} else {
		children = []app.UI{
			app.H2().ID("welcomeTitle").Text("Dziennik jest pusty"),
			app.P().Text("Jak chcesz zacząć?"),
			app.Button().ID("welcomeStart").Class("welcome-action").Type("button").
				OnClick(func(ctx app.Context, e app.Event) { m.measureClick() }).
				Body(
					app.Span().Text("Rozpocznij pomiar"),
					app.Span().Class("welcome-sub").Text("Pierwszy interwał zacznie się teraz"),
				),
			// Button-styled label for the hidden file input below: activating
			// it opens the same picker as the backup panel's #importFile.
			// The input keeps that id (the panel is not rendered in this
			// branch, so there is never a duplicate) and the change handler
			// is the existing import preview flow.
			app.Label().ID("welcomeImport").Class("welcome-action").For("importFile").Body(
				app.Span().Text("Kontynuuj z pliku"),
				app.Span().Class("welcome-sub").Text("Wczytaj eksport interwałów z innego urządzenia"),
			),
			app.Input().Type("file").ID("importFile").Accept(".json,application/json,.txt,text/plain").Hidden(true).
				OnChange(func(ctx app.Context, e app.Event) { m.importFileChanged() }),
		}
	}
	// Import feedback lives in #importStatus inside the backup panel,
	// which is not rendered in this branch. Mirror the same status
	// element here while a message is pending; the shared flow clears
	// it on a successful preview. The id cannot collide: only one of
	// the two branches renders at a time. Rendered only when
	// non-empty, so a clean welcome screen carries no empty node.
	if m.importStatus != "" {
		children = append(children,
			app.P().ID("importStatus").Role("status").Aria("live", "polite").Text(m.importStatus))
	}
	return app.Section().ID("welcome").Class("card").Aria("labelledby", "welcomeTitle").Body(children...)
}
