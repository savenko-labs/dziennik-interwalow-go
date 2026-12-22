package main

import app "github.com/maxence-charriere/go-app/v11/pkg/app"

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
	if m.welcomeVisible() {
		return app.Main().Body(
			&HeaderC{M: m},
			&StorageErrorC{M: m},
			&AppUpdateC{M: m},
			&WelcomeC{M: m},
			&MessageC{M: m},
			&ReviewC{M: m},
			&SessionViewC{M: m},
			&ConfirmDialogC{M: m},
		)
	}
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
		app.H1().Text("Dziennik interwałów 2"),
		app.Button().ID("openAnalysis").Disabled(m.broken()).Hidden(m.welcomeVisible()).Text("Atlas dnia").
			OnClick(func(ctx app.Context, e app.Event) { m.openAnalysis() }),
	)
}

// --- storage error -----------------------------------------------------------------

type StorageErrorC struct{ comp }

func (c *StorageErrorC) OnMount(ctx app.Context) { c.mount(ctx, "storageError") }

func (c *StorageErrorC) Render() app.UI {
	m := c.M
	// In the broken-welcome variant the welcome card carries the
	// message, so suppress the duplicate here. The main branch never
	// renders in that variant, and broken-with-future still shows it.
	return app.Div().ID("storageError").Class("card").Role("alert").
		Hidden(!m.showStorageError || m.brokenWelcome()).Text(m.storageError)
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
