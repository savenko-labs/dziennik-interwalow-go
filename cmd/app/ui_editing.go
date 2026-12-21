package main

import app "github.com/maxence-charriere/go-app/v11/pkg/app"

// Entry note editor panel.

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
