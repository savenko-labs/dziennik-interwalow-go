package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	app "github.com/maxence-charriere/go-app/v11/pkg/app"

	"dziennik-interwalow-go/internal/journal"
)

// Atlas dialog (index.html #analysis) and the shared confirmation dialog
// (#dialog), mirroring js/analysis-ui.js and js/presentation.js ask().

type AnalysisC struct{ comp }

func (c *AnalysisC) OnMount(ctx app.Context) {
	c.mount(ctx, "analysis")
	c.M.kickAnalysisLoop(ctx)
}

func labeledInput(label string, input app.UI) app.UI {
	return app.Label().Body(app.Text(label), input)
}

func (c *AnalysisC) Render() app.UI {
	m := c.M
	st := m.state()

	barSpans := []app.UI{}
	partRows := []app.UI{}
	if m.axis != nil {
		span := m.axis.End - m.axis.Start
		for i, p := range m.axis.Parts {
			idx := i
			color := m.partColor(p)
			title := m.partTitle(p)
			width := 0.0
			if span > 0 {
				width = (p.To - p.From) * 100 / span
			}
			bar := app.Span().Attr("style",
				"width:"+strconv.FormatFloat(width, 'f', -1, 64)+"%;background:"+color).
				Title(title)
			if len(p.IDs) > 0 {
				bar = bar.OnClick(func(ctx app.Context, e app.Event) { m.selectPart(idx) })
			}
			barSpans = append(barSpans, bar)
			style := "--segment:" + color
			if len(p.IDs) > 0 {
				partRows = append(partRows, app.Button().Attr("style", style).Text(title).
					OnClick(func(ctx app.Context, e app.Event) { m.selectPart(idx) }))
			} else {
				partRows = append(partRows, app.P().Attr("style", style).Text(title))
			}
		}
	}

	undoButtons := []app.UI{}
	for _, b := range st.Collections.AI {
		if b.Status != "reviewed" || len(b.Undo) == 0 {
			continue
		}
		at := 0.0
		if b.UpdatedAt != nil {
			at = *b.UpdatedAt
		}
		batchID := b.ID
		undoButtons = append(undoButtons, app.Button().
			Text("Cofnij partię · "+journal.FormatDateTimePL(at, localLoc())).
			OnClick(func(ctx app.Context, e app.Event) { m.undoBatchClick(batchID) }))
	}

	pageOptions := []app.UI{}
	for _, o := range m.aiPageOptions {
		pageOptions = append(pageOptions, app.Option().Value(o.Value).Selected(m.aiPage == o.Value).Text(o.Label))
	}

	return app.Dialog().ID("analysis").Aria("labelledby", "analysisTitle").
		On("close", func(ctx app.Context, e app.Event) { m.analysisClosed() }).
		Body(
			app.Header().Body(
				app.H2().ID("analysisTitle").Text("Atlas dnia"),
				app.Button().ID("closeAnalysis").Text("Wróć do dziennika").
					OnClick(func(ctx app.Context, e app.Event) { m.closeAnalysisDialog() }),
			),
			app.Label().Body(
				app.Text("Dzień "),
				app.Input().Type("date").ID("axisDate").Value(m.axisDate).
					OnChange(func(ctx app.Context, e app.Event) {
						m.axisDateChanged(ctx.JSSrc().Get("value").String())
					}).
					OnInput(func(ctx app.Context, e app.Event) {
						m.axisDateChanged(ctx.JSSrc().Get("value").String())
					}),
			),
			app.P().ID("axisSummary").Text(m.axisSummary),
			app.Div().ID("axisBar").Aria("label", "Oś dnia").Body(barSpans...),
			app.Div().ID("axisParts").Body(partRows...),
			app.Details().Body(
				app.Summary().Text("Klastry i źródła"),
				labeledInput("Szukaj nazwy lub aliasu ", app.Input().Type("search").ID("clusterSearch").Value(m.clusterSearch).
					OnInput(func(ctx app.Context, e app.Event) {
						m.clusterSearch = ctx.JSSrc().Get("value").String()
						m.dispatch("clusters")
					})),
				&ClusterListC{M: m},
				labeledInput("Nazwa nowego klastra ", app.Input().ID("clusterName").MaxLength(160).Value(m.newClusterName).
					OnInput(func(ctx app.Context, e app.Event) {
						m.newClusterName = ctx.JSSrc().Get("value").String()
					})),
				labeledInput("Kolor ", app.Input().Type("color").ID("clusterColor").Value(m.newClusterColor).
					OnInput(func(ctx app.Context, e app.Event) {
						m.newClusterColor = ctx.JSSrc().Get("value").String()
					}).
					OnChange(func(ctx app.Context, e app.Event) {
						m.newClusterColor = ctx.JSSrc().Get("value").String()
					})),
				app.Button().ID("addCluster").Text("Dodaj klaster").
					OnClick(func(ctx app.Context, e app.Event) { m.addClusterClick() }),
			),
			app.Section().ID("axisDetail").TabIndex(-1).Body(m.detailChildren()...),
			app.DataList().ID("clusterStates").Body(
				app.Option().Value("Aktywny"),
				app.Option().Value("Półaktywny"),
				app.Option().Value("Porzucony"),
			),
			app.Details().Body(
				app.Summary().Text("Klasyfikacja z własnym modelem"),
				labeledInput("Część historii ", app.Select().ID("aiPage").Disabled(len(m.aiPageOptions) == 0).
					OnChange(func(ctx app.Context, e app.Event) {
						m.aiPageChanged(ctx.JSSrc().Get("value").String())
					}).Body(pageOptions...)),
				app.Button().ID("aiPrepare").Disabled(len(m.aiPageOptions) == 0).Text("Przygotuj żądanie").
					OnClick(func(ctx app.Context, e app.Event) { m.prepareAI() }),
				app.Div().ID("requestPanel").Hidden(!m.aiRequestPanelOpen).Body(
					labeledInput("Treść dla modelu", app.Textarea().ID("requestText").ReadOnly(true).Text(m.aiRequestText)),
					app.Button().ID("aiDownload").Text("Zapisz partię i pobierz JSON").
						OnClick(func(ctx app.Context, e app.Event) { m.downloadBatchClick() }),
				),
				labeledInput("Wczytaj odpowiedź JSON ", app.Input().Type("file").ID("aiFile").Accept(".json,application/json").
					OnChange(func(ctx app.Context, e app.Event) { m.aiFileChanged() })),
				labeledInput("Lub wklej odpowiedź", app.Textarea().ID("aiText").Text(m.aiText).
					OnInput(func(ctx app.Context, e app.Event) {
						m.aiText = ctx.JSSrc().Get("value").String()
					})),
				app.Button().ID("aiReview").Text("Sprawdź odpowiedź").
					OnClick(func(ctx app.Context, e app.Event) { m.reviewAIClick() }),
				app.Div().ID("aiRows").Body(m.aiCards()...),
				app.Button().ID("aiCommit").Hidden(m.aiReview == nil || len(m.aiChoices) == 0).Text("Zatwierdź decyzje").
					OnClick(func(ctx app.Context, e app.Event) { m.applyAIClick() }),
				app.Div().ID("aiHistory").Body(undoButtons...),
				app.Button().ID("decisionsExport").Text("Pobierz decyzje dla telefonu").
					OnClick(func(ctx app.Context, e app.Event) { m.decisionsExportClick() }),
			),
			app.P().ID("analysisStatus").Role("status").Text(m.analysisStatus),
		)
}

// --- cluster list -----------------------------------------------------------------------

type ClusterListC struct{ comp }

func (c *ClusterListC) OnMount(ctx app.Context) { c.mount(ctx, "clusters") }

func (c *ClusterListC) Render() app.UI {
	m := c.M
	rows := []app.UI{}
	for _, row := range m.clusterRows() {
		cl := row.Cluster
		label := fmt.Sprintf("%s%s · %d", map[bool]string{true: "★ ", false: ""}[cl.Pinned], cl.Name, row.Count)
		rows = append(rows, app.Button().Attr("style", "--segment:"+cl.Color).Text(label).
			OnClick(func(ctx app.Context, e app.Event) { m.selectCluster(cl.ID) }))
	}
	return app.Div().ID("clusterList").Body(rows...)
}

// --- axis detail (sources) -----------------------------------------------------------------

func findAssignmentRaw(st journal.State, entryID string) *journal.Assignment {
	for i := range st.Collections.Classifications {
		if st.Collections.Classifications[i].ID == entryID {
			a := st.Collections.Classifications[i]
			return &a
		}
	}
	return nil
}

func (m *Model) detailChildren() []app.UI {
	st := m.state()
	out := []app.UI{}
	switch m.detailKind {
	case "part":
		out = append(out, app.H3().Text("Źródła"))
		for _, ref := range m.detailRefs {
			if ref.Running {
				out = append(out, app.P().Text("Aktywny pomiar"))
				continue
			}
			if e, idx := findEntry(st, ref.ID); idx >= 0 {
				out = append(out, m.entryDetailBlock(e)...)
			}
		}
	case "cluster":
		cluster := findCluster(st, m.detailClusterID)
		if cluster == nil {
			return nil
		}
		ms, ids := journal.ClusterProfile(st, cluster.ID)
		out = append(out,
			app.H3().Text(cluster.Name),
			app.P().Text(fmt.Sprintf("Rozliczony czas: %d min · wpisy i wzmianki: %d",
				int(math.Round(ms/60000)), len(ids))),
		)
		parentOptions := []app.UI{app.Option().Value("").Selected(m.clusterFormParent == "").Text("Brak")}
		for _, other := range st.Collections.Clusters {
			if other.ID != cluster.ID {
				parentOptions = append(parentOptions,
					app.Option().Value(other.ID).Selected(m.clusterFormParent == other.ID).Text(other.Name))
			}
		}
		out = append(out,
			labeledInput("Nazwa ", app.Input().Value(m.clusterFormName).MaxLength(160).Aria("label", "Nazwa klastra").
				OnInput(func(ctx app.Context, e app.Event) {
					m.clusterFormName = ctx.JSSrc().Get("value").String()
				})),
			labeledInput("Kolor ", app.Input().Type("color").Value(m.clusterFormColor).Aria("label", "Kolor klastra").
				OnInput(func(ctx app.Context, e app.Event) {
					m.clusterFormColor = ctx.JSSrc().Get("value").String()
				}).
				OnChange(func(ctx app.Context, e app.Event) {
					m.clusterFormColor = ctx.JSSrc().Get("value").String()
				})),
			labeledInput("Aliasy po przecinku ", app.Input().Value(m.clusterFormAliases).
				OnInput(func(ctx app.Context, e app.Event) {
					m.clusterFormAliases = ctx.JSSrc().Get("value").String()
				})),
			labeledInput("Stan ", app.Input().Value(m.clusterFormStatus).MaxLength(80).List("clusterStates").
				OnInput(func(ctx app.Context, e app.Event) {
					m.clusterFormStatus = ctx.JSSrc().Get("value").String()
				})),
			labeledInput("Klaster nadrzędny ", app.Select().
				OnChange(func(ctx app.Context, e app.Event) {
					m.clusterFormParent = ctx.JSSrc().Get("value").String()
				}).Body(parentOptions...)),
			labeledInput("Przypnij ", app.Input().Type("checkbox").Checked(m.clusterFormPinned).
				OnChange(func(ctx app.Context, e app.Event) {
					m.clusterFormPinned = ctx.JSSrc().Get("checked").Bool()
				})),
			app.Button().Text("Zapisz klaster").
				OnClick(func(ctx app.Context, e app.Event) { m.saveClusterClick() }),
		)
		for _, id := range ids {
			if e, idx := findEntry(st, id); idx >= 0 {
				out = append(out, m.entryDetailBlock(e)...)
			}
		}
	}
	return out
}

func (m *Model) entryDetailBlock(entry journal.Entry) []app.UI {
	st := m.state()
	out := []app.UI{
		app.Strong().Text(spanEntry(entry, localLoc())),
		app.P().Text(orEmpty(entry.Note, "Bez notatki")),
		app.Button().Text("Otwórz wpis w dzienniku").
			OnClick(func(ctx app.Context, e app.Event) {
				m.closeAnalysisDialog()
				m.showOriginal(entry)
			}),
	}
	a := findAssignmentRaw(st, entry.ID)
	if a != nil && len(a.ClusterIDs) > 0 {
		prefix := "Przypisanie · "
		if a.Kind == "mixed" {
			prefix = "Wzmianki · "
		}
		names := []string{}
		for _, cid := range a.ClusterIDs {
			if cl := findCluster(st, cid); cl != nil {
				names = append(names, cl.Name)
			} else {
				names = append(names, cid)
			}
		}
		out = append(out, app.P().Text(prefix+strings.Join(names, " + ")))
	}
	if a != nil && a.Origin == "ai" && a.EntryRevision != entry.RevisionID {
		out = append(out, app.P().Text("Treść wpisu zmieniła się po klasyfikacji."))
	}
	if a != nil && a.Reason != "" {
		out = append(out, app.P().Text("Uzasadnienie AI · "+a.Reason))
	}
	out = append(out, m.assignmentEditor(entry))
	return out
}

func (m *Model) assignmentEditor(entry journal.Entry) app.UI {
	st := m.state()
	open := m.assignEntryID == entry.ID
	children := []app.UI{app.Summary().Text("Popraw przypisanie")}
	if open {
		for _, c := range st.Collections.Clusters {
			cl := c
			children = append(children, app.Label().Body(
				app.Input().Type("checkbox").Checked(m.assignChecks[cl.ID]).
					OnChange(func(ctx app.Context, e app.Event) {
						m.assignChecks[cl.ID] = ctx.JSSrc().Get("checked").Bool()
					}),
				app.Text(" "+cl.Name),
			))
		}
		durSec := (entry.End - entry.Start) / 1000
		for i, seg := range m.assignSegments {
			idx := i
			options := []app.UI{}
			for _, c := range st.Collections.Clusters {
				options = append(options, app.Option().Value(c.ID).Selected(seg.ClusterID == c.ID).Text(c.Name))
			}
			children = append(children, app.FieldSet().Body(
				app.Legend().Text("Rozliczony odcinek"),
				app.Label().Body(
					app.Text("Od sekundy"),
					app.Input().Type("number").Min(0).Step(0.001).Max(strconv.FormatFloat(durSec, 'f', -1, 64)).
						Value(m.assignSegments[idx].FromSec).
						OnInput(func(ctx app.Context, e app.Event) {
							if idx < len(m.assignSegments) {
								m.assignSegments[idx].FromSec = ctx.JSSrc().Get("value").String()
							}
						}),
				),
				app.Label().Body(
					app.Text("Do sekundy"),
					app.Input().Type("number").Min(0).Step(0.001).Max(strconv.FormatFloat(durSec, 'f', -1, 64)).
						Value(m.assignSegments[idx].ToSec).
						OnInput(func(ctx app.Context, e app.Event) {
							if idx < len(m.assignSegments) {
								m.assignSegments[idx].ToSec = ctx.JSSrc().Get("value").String()
							}
						}),
				),
				app.Select().Aria("label", "Klaster odcinka").
					OnChange(func(ctx app.Context, e app.Event) {
						if idx < len(m.assignSegments) {
							m.assignSegments[idx].ClusterID = ctx.JSSrc().Get("value").String()
						}
					}).Body(options...),
				app.Button().Text("Usuń odcinek").
					OnClick(func(ctx app.Context, e app.Event) { m.removeSegment(idx) }),
			))
		}
		if len(st.Collections.Clusters) > 1 {
			children = append(children, app.Button().Text("Rozlicz część mieszanego wpisu").
				OnClick(func(ctx app.Context, e app.Event) { m.addSegment() }))
		}
		children = append(children, app.Button().Text("Zapisz ręczne przypisanie").
			OnClick(func(ctx app.Context, e app.Event) { m.saveAssignmentClick(entry.ID) }))
	}
	return app.Details().Open(open).
		OnToggle(func(ctx app.Context, e app.Event) {
			if ctx.JSSrc().Get("open").Bool() {
				m.initAssignEditor(entry)
				m.dispatch("analysis")
			} else if m.assignEntryID == entry.ID {
				m.assignEntryID = ""
			}
		}).
		Body(children...)
}

// --- AI review cards --------------------------------------------------------------------------

func (m *Model) aiCards() []app.UI {
	if m.aiReview == nil {
		return nil
	}
	review := m.aiReview
	out := []app.UI{}
	for _, cand := range review.Candidates {
		cluster := cand.Cluster
		children := []app.UI{app.Text(cluster.Name)}
		if cand.Blocked != "" {
			children = append(children, app.Span().Text(cand.Blocked))
		} else {
			choice := m.aiChoices[cluster.ID]
			children = append(children, app.Select().Aria("label", "Decyzja dla "+cluster.Name).
				OnChange(func(ctx app.Context, e app.Event) {
					m.aiChoices[cluster.ID] = ctx.JSSrc().Get("value").String()
				}).
				Body(
					app.Option().Value("accept").Selected(choice == "accept").Text("Dodaj do słownika"),
					app.Option().Value("reject").Selected(choice == "reject").Text("Odrzuć"),
				))
		}
		out = append(out, app.Article().Class("ai-review").Body(children...))
	}
	dict := map[string]journal.DictEntry{}
	for _, d := range review.Dictionary {
		dict[d.ID] = d
	}
	for _, row := range review.Rows {
		orig := "Usunięty wpis"
		if row.Found {
			orig = row.Entry.Note
		}
		names := []string{}
		for _, cid := range row.Proposal.ClusterIDs {
			if d, ok := dict[cid]; ok {
				names = append(names, d.Name)
			} else {
				names = append(names, cid)
			}
		}
		joined := strings.Join(names, " + ")
		if joined == "" {
			joined = "Bez przypisania"
		}
		side := []app.UI{
			app.Strong().Text(joined),
			app.P().Text(row.Proposal.Quote + " · " + row.Proposal.Reason),
		}
		if row.Blocked != "" {
			side = append(side, app.P().Text(row.Blocked))
		} else {
			choice := m.aiChoices[row.Proposal.EntryID]
			options := []app.UI{
				app.Option().Value("accept").Selected(choice == "accept").Text("Przyjmij"),
				app.Option().Value("reject").Selected(choice == "reject").Text("Odrzuć"),
				app.Option().Value("").Selected(choice == "").Text("Zostaw na później"),
			}
			for _, d := range review.Dictionary {
				v := "pick:" + d.ID
				options = append(options, app.Option().Value(v).Selected(choice == v).Text("Popraw na "+d.Name))
			}
			entryID := row.Proposal.EntryID
			side = append(side, app.Select().Aria("label", "Decyzja dla "+entryID).
				OnChange(func(ctx app.Context, e app.Event) {
					m.aiChoices[entryID] = ctx.JSSrc().Get("value").String()
				}).Body(options...))
		}
		out = append(out, app.Article().Class("ai-review").Body(
			app.P().Text("Oryginał · "+orig),
			app.Div().Body(side...),
		))
	}
	return out
}

// --- confirmation dialog ---------------------------------------------------------------------------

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
