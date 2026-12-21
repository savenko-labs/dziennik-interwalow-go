package main

import app "github.com/maxence-charriere/go-app/v11/pkg/app"

// Shared confirmation dialog (#dialog) and its Ask/confirm actions.

type ConfirmDialogC struct{ comp }

func (c *ConfirmDialogC) OnMount(ctx app.Context) { c.mount(ctx, "dialog") }

func (c *ConfirmDialogC) Render() app.UI {
	m := c.M
	title, text, label := "", "", ""
	if m.confirm != nil {
		title = m.confirm.Title
		text = m.confirm.Text
		label = m.confirm.Label
	}
	return app.Dialog().ID("dialog").Aria("labelledby", "dialogTitle").Aria("describedby", "dialogText").
		On("cancel", func(ctx app.Context, e app.Event) { m.confirmEscaped() }).
		Body(
			app.H2().ID("dialogTitle").Text(title),
			app.P().ID("dialogText").Text(text),
			app.Div().Class("row").Body(
				app.Button().ID("cancelDialog").AutoFocus(true).Text("Anuluj").
					OnClick(func(ctx app.Context, e app.Event) { m.confirmCancel() }),
				app.Button().ID("confirmDialog").Text(label).
					OnClick(func(ctx app.Context, e app.Event) { m.confirmAccept() }),
			),
		)
}

type confirmReq struct {
	Title  string
	Text   string
	Label  string
	Action func()
}

func (m *Model) Ask(title, text, label string, action func()) {
	m.confirm = &confirmReq{Title: title, Text: text, Label: label, Action: action}
	m.dispatch("dialog")
	m.deferAfterRender("dialog", func() {
		if dialogIsOpen("dialog") {
			focusByID("cancelDialog", false)
		} else {
			showModalByID("dialog")
		}
	})
}

func (m *Model) confirmCancel() {
	closeDialogByID("dialog")
	m.confirm = nil
	m.dispatch("dialog")
}

func (m *Model) confirmAccept() {
	req := m.confirm
	m.confirm = nil
	closeDialogByID("dialog")
	m.dispatch("dialog")
	if req != nil && req.Action != nil {
		req.Action()
	}
}

func (m *Model) confirmEscaped() { m.confirm = nil }
