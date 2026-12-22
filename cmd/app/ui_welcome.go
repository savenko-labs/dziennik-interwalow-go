package main

import app "github.com/maxence-charriere/go-app/v11/pkg/app"

// Empty-app welcome screen (phone only): shown on a loaded, intact,
// completely empty journal. Starting a measurement or confirming an
// import makes the state non-empty, so the condition turns false on
// its own and the normal main screen renders; no flag is kept.
func (m *Model) welcomeVisible() bool {
	if !m.loaded || m.desktop || m.broken() {
		return false
	}
	st := m.state()
	return len(st.Entries) == 0 && st.Current == nil && st.Session == nil
}

// --- welcome -----------------------------------------------------------------------

type WelcomeC struct{ comp }

func (c *WelcomeC) OnMount(ctx app.Context) { c.mount(ctx, "welcome") }

func (c *WelcomeC) Render() app.UI {
	m := c.M
	children := []app.UI{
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
