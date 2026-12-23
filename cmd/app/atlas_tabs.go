package main

import (
	"strconv"
	"time"

	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// Analytics hub state helpers. Everything renders inside AnalysisC, so a
// single dispatch("analysis") refreshes the active tab.

func (m *Model) ensureTabDefaults() {
	if m.analysisTab == "" {
		m.analysisTab = "overview"
		if m.desktop {
			m.analysisTab = "day"
		}
	}
	if m.hourMetric == "" {
		m.hourMetric = "intensity"
	}
	if m.trendMode == "" {
		m.trendMode = "week"
	}
	if m.progressMode == "" {
		m.progressMode = "month"
	}
}

func (m *Model) switchTab(tab string) {
	m.analysisTab = tab
	if !m.desktop && m.analysisOpen && m.analysisHistoryDepth > 0 {
		pushAnalysisHistory(m, tab, true)
	}
	m.dispatch("analysis")
}

func (m *Model) atlasTabsNav() app.UI {
	m.ensureTabDefaults()
	tabs := []struct{ id, label string }{}
	if m.desktop {
		tabs = []struct{ id, label string }{
			{"day", "Dzień"},
			{"activities", "Aktywności"},
			{"trends", "Trendy"},
			{"progress", "Postęp"},
		}
	} else {
		tabs = []struct{ id, label string }{
			{"overview", "Przegląd"},
			{"activities", "Aktywności"},
			{"progress", "Postęp"},
		}
	}
	buttons := []app.UI{}
	for _, t := range tabs {
		tab := t
		active := m.analysisTab == tab.id
		cls := "atlas-tab"
		if active {
			cls += " atlas-tab-active"
		}
		buttons = append(buttons, app.Button().ID("atlasTab-"+tab.id).Class(cls).
			Attr("aria-current", strconv.FormatBool(active)).
			Text(tab.label).
			OnClick(func(ctx app.Context, e app.Event) { m.switchTab(tab.id) }))
	}
	return app.Nav().Class("atlas-tabs").Aria("label", "Zakładki Atlasu").Body(buttons...)
}

func (m *Model) atlasTabBody() app.UI {
	m.ensureTabDefaults()
	if m.desktop {
		switch m.analysisTab {
		case "activities":
			return m.atlasActivitiesTab()
		case "trends":
			return m.atlasTrendsTab()
		case "progress":
			return m.atlasProgressTab()
		default:
			return m.atlasDayTab()
		}
	}
	switch m.analysisTab {
	case "overview":
		return m.atlasOverviewTab()
	case "day-detail":
		return app.Section().ID("atlasDayDetail").Body(
			app.Button().ID("dayDetailBack").Text("← Wróć do poprzedniego widoku").
				OnClick(func(ctx app.Context, e app.Event) { m.backFromDayDetail() }),
			m.atlasDayTab(),
		)
	case "activities":
		return m.atlasActivitiesTab()
	case "progress":
		return m.atlasProgressTab()
	default:
		return m.atlasOverviewTab()
	}
}

func (m *Model) atlasOverviewTab() app.UI {
	return m.atlasOverview()
}

func (m *Model) todayKey() string {
	zone := m.state().TimeZone
	if zone == "" {
		zone = "Europe/Warsaw"
	}
	day := journal.DayKey(m.now(), zone)
	if day == "" {
		day = journal.FormatDate(m.now(), localLoc())
	}
	return day
}

// jumpToDayEntry cross-links analytics views to day detail: selects the
// day, expands the entry and scrolls it into view after render.
func (m *Model) jumpToDayEntry(day, entryID string) {
	if day == "" {
		return
	}
	m.axisDate = day
	m.expandedEntryID = entryID
	previousTab := m.analysisTab
	m.analysisTab = "day-detail"
	if m.desktop {
		m.analysisTab = "day"
	}
	if !m.desktop && m.analysisOpen {
		pushAnalysisHistory(m, "day-detail", previousTab == "day-detail")
	}
	m.hourSelSet = false
	m.redrawAnalysisCleared()
	m.dispatch("analysis")
	if entryID != "" {
		id := "day-entry-" + entryID
		m.deferAfterRender("analysis", func() { scrollIntoViewByID(id, "center") })
	}
}

func (m *Model) shiftAxisDay(delta int) {
	day, err := journal.AddDays(m.axisDate, delta)
	if err != nil {
		return
	}
	m.expandedEntryID = ""
	m.hourSelSet = false
	m.axisDateChanged(day)
}

func (m *Model) setHourMetric(metric string) {
	m.hourMetric = metric
	m.dispatch("analysis")
}

func (m *Model) toggleHour(h int) {
	if m.hourSelSet && m.selectedHour == h {
		m.hourSelSet = false
	} else {
		m.selectedHour = h
		m.hourSelSet = true
	}
	m.dispatch("analysis")
}

func (m *Model) toggleDayEntry(id string) {
	if m.expandedEntryID == id {
		m.expandedEntryID = ""
	} else {
		m.expandedEntryID = id
	}
	m.dispatch("analysis")
}

// periodBounds resolves a week/month period (offset in periods from the
// current one) into day strings and millisecond bounds.
func (m *Model) periodBounds(mode string, offset int) (startDay, endDay string, fromMs, toMs float64) {
	st := m.state()
	loc := m.zoneLoc()
	today, err := time.ParseInLocation("2006-01-02", m.todayKey(), loc)
	if err != nil {
		today = m.nowTime()
	}
	if mode == "month" {
		first := time.Date(today.Year(), today.Month()+time.Month(offset), 1, 0, 0, 0, 0, loc)
		startDay = first.Format("2006-01-02")
		endDay = first.AddDate(0, 1, 0).Format("2006-01-02")
	} else {
		offsetFromMonday := (int(today.Weekday()) + 6) % 7
		monday := today.AddDate(0, 0, -offsetFromMonday+offset*7)
		startDay = monday.Format("2006-01-02")
		endDay = monday.AddDate(0, 0, 7).Format("2006-01-02")
	}
	fromMs, _, _ = journal.DayBounds(st, startDay)
	toMs, _, _ = journal.DayBounds(st, endDay)
	return startDay, endDay, fromMs, toMs
}

func (m *Model) nowTime() time.Time {
	return time.UnixMilli(int64(m.now())).In(m.zoneLoc())
}
