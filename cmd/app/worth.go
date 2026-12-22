package main

import (
	"fmt"
	"strings"
	"time"

	"dziennik-interwalow-go/internal/journal"
)

// Worth presentation: one consistent color per AI worth everywhere, always
// paired with a text label (never color alone).

var worthColors = map[string]string{
	"routine":     "#8a8a8a",
	"development": "#3d9a50",
	"important":   "#14632f",
	"recovery":    "#3a7bd5",
	"relations":   "#e08a3c",
	"enjoyment":   "#8e44ad",
	"distraction": "#c1666b",
	"mixed":       "#8873ac",
	"unknown":     "#cfcfcf",
}

var worthLabels = map[string]string{
	"routine":     "Rutyna",
	"development": "Rozwój",
	"important":   "Ważne",
	"recovery":    "Regeneracja",
	"relations":   "Relacje",
	"enjoyment":   "Przyjemność",
	"distraction": "Rozproszenie",
	"mixed":       "Mieszane",
	"unknown":     "Bez oceny",
}

func worthLabel(code string) string {
	if code == "" {
		return worthLabels["unknown"]
	}
	if l, ok := worthLabels[code]; ok {
		return l
	}
	return worthLabels["unknown"]
}

// worthColorFor returns the chart color for a slice/entry worth. Mixed
// unallocated slices use the mixed grey-violet.
func worthColorFor(code string, mixedUnallocated bool) string {
	if mixedUnallocated {
		return worthColors["mixed"]
	}
	if c, ok := worthColors[code]; ok {
		return c
	}
	return worthColors["unknown"]
}

func tagLabel(code string) string {
	switch code {
	case "sport":
		return "Sport"
	case "social":
		return "Z ludźmi"
	case "sedentary":
		return "Siedzący tryb"
	}
	return code
}

func kindLabel(code string) string {
	switch code {
	case "milestone":
		return "Kamień milowy"
	case "closure":
		return "Domknięcie"
	case "discovery":
		return "Odkrycie"
	case "increment":
		return "Przyrost"
	case "failed_attempt":
		return "Nieudana próba"
	}
	return code
}

func kindGlyph(code string) string {
	switch code {
	case "milestone":
		return "★"
	case "closure":
		return "✓"
	case "discovery":
		return "◉"
	case "increment":
		return "•"
	case "failed_attempt":
		return "–"
	}
	return "•"
}

func metricLabel(metric string) string {
	switch metric {
	case "novelty":
		return "Nowość"
	case "progress":
		return "Postęp"
	default:
		return "Intensywność"
	}
}

var polishMonths = []string{
	"styczeń", "luty", "marzec", "kwiecień", "maj", "czerwiec",
	"lipiec", "sierpień", "wrzesień", "październik", "listopad", "grudzień",
}

func monthLabel(day string) string {
	t, err := time.Parse("2006-01-02", day)
	if err != nil {
		return day
	}
	return fmt.Sprintf("%s %d", polishMonths[int(t.Month())-1], t.Year())
}

// durationText renders milliseconds as Polish minutesText.
func durationText(ms float64) string {
	return minutesText(int(ms/60000 + 0.5))
}

// hoursText renders milliseconds as hours with one decimal.
func hoursText(ms float64) string {
	return fmt.Sprintf("%.1f godz.", ms/3600000)
}

func starText(stars int) string {
	if stars <= 0 {
		return ""
	}
	return strings.Repeat("★", stars)
}

// entryDisplayTitle implements the title priority: AI title, else the
// single-cluster name, else the original note.
func (m *Model) entryDisplayTitle(st journal.State, e journal.Entry) string {
	if t := journal.AITitle(e); t != "" {
		return t
	}
	if a := m.currentAssignmentFor(e); a != nil && a.Kind == "single" && len(a.ClusterIDs) > 0 {
		if cl := findCluster(st.Collections.Clusters, a.ClusterIDs[0]); cl != nil {
			return cl.Name
		}
	}
	return e.Note
}
