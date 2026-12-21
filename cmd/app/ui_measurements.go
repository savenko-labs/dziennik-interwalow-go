package main

import (
	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// Live timer and the measure (start/stop) action button.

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
