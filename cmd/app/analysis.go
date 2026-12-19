package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	app "github.com/maxence-charriere/go-app/v11/pkg/app"

	"dziennik-interwalow-go/internal/journal"
)

// Analysis flows (js/analysis-ui.js): day axis, cluster management,
// manual assignment editor and the AI classification round-trip. Strings
// mirror the JS originals exactly.

var axisLabels = map[string]string{
	"gap":     "Brak zapisu",
	"mixed":   "Mieszane",
	"overlap": "Nakładanie wpisów",
	"running": "Trwa",
	"unknown": "Bez przypisania",
}

var axisColors = map[string]string{
	"gap":     "transparent",
	"mixed":   "#8873ac",
	"overlap": "#b55138",
	"running": "#366bcd",
	"unknown": "#929292",
}

func snapshotOf(st journal.State) *journal.Snapshot {
	if st.LocalTransfer != nil {
		return st.LocalTransfer.Snapshot
	}
	return nil
}

func (m *Model) zoneLoc() *time.Location {
	st := m.state()
	if loc, err := journal.LoadZone(st.TimeZone); err == nil {
		return loc
	}
	return localLoc()
}

// partTitle mirrors the axis part title in drawDay().
func (m *Model) partTitle(p journal.AxisPart) string {
	st := m.state()
	loc := m.zoneLoc()
	to := journal.FormatClock(p.To, loc)
	if p.To == m.axis.End {
		to = "24:00"
	}
	name := axisLabels[p.Kind]
	if name == "" {
		name = axisLabels["unknown"]
	}
	if p.ClusterID != nil {
		for _, c := range st.Collections.Clusters {
			if c.ID == *p.ClusterID {
				name = c.Name
				break
			}
		}
	}
	return journal.FormatClock(p.From, loc) + "–" + to + " · " + name
}

func (m *Model) partColor(p journal.AxisPart) string {
	st := m.state()
	if p.ClusterID != nil {
		for _, c := range st.Collections.Clusters {
			if c.ID == *p.ClusterID {
				return c.Color
			}
		}
	}
	if c, ok := axisColors[p.Kind]; ok {
		return c
	}
	return axisColors["unknown"]
}

func (m *Model) setAnalysisStatus(s string) { m.analysisStatus = s }

func (m *Model) clearAIPreview() {
	m.previewNumber++
	m.aiReview = nil
	m.aiPendingBatch = nil
	m.aiRequestPanelOpen = false
	m.aiRequestText = ""
	m.aiChoices = map[string]string{}
}

// --- open / close / redraw -----------------------------------------------------

func (m *Model) openAnalysis() {
	if m.broken() {
		return
	}
	st := m.state()
	at := m.now()
	if m.desktop {
		latest := 0.0
		for _, e := range st.Entries {
			latest = maxf(latest, e.End)
		}
		at = latest
		if snap := snapshotOf(st); snap != nil && snap.Current != nil && snap.At != nil && *snap.At != 0 {
			at = *snap.At
		}
		if at == 0 {
			at = m.now()
		}
	}
	zone := st.TimeZone
	if zone == "" {
		zone = "Europe/Warsaw"
	}
	day := journal.DayKey(at, zone)
	if day == "" {
		day = journal.FormatDate(at, localLoc())
	}
	m.axisDate = day
	m.redrawAnalysis(true)
	m.analysisOpen = true
	m.dispatch("analysis")
	m.dispatch("clusters")
	m.deferAfterRender("analysis", func() { showModalByID("analysis") })
}

// closeAnalysisDialog closes the dialog; cleanup happens in the close
// event handler (analysisClosed), mirroring js/analysis-ui.js.
func (m *Model) closeAnalysisDialog() { closeDialogByID("analysis") }

func (m *Model) analysisClosed() {
	m.analysisOpen = false
	m.clearAIPreview()
	m.aiText = ""
	setInputValueByID("aiText", "")
	m.analysisStatus = ""
	m.detailKind = ""
	m.detailRefs = nil
	m.detailIDs = nil
	m.detailClusterID = ""
	m.assignEntryID = ""
	m.dispatch("analysis")
}

// kickAnalysisLoop mirrors the 60 s redraw interval (phone only).
func (m *Model) kickAnalysisLoop(ctx app.Context) {
	var loop func(app.Context)
	loop = func(c app.Context) {
		if m.loaded && m.desktop {
			return
		}
		if m.analysisOpen {
			m.redrawAnalysis(false)
			m.dispatch("analysis")
		}
		c.After(60*time.Second, loop)
	}
	ctx.After(60*time.Second, loop)
}

func (m *Model) redrawAnalysis(clearDetail bool) {
	st := m.state()
	day := m.axisDate
	if day == "" {
		day = journal.DayKey(m.now(), st.TimeZone)
		if day == "" {
			day = journal.FormatDate(m.now(), localLoc())
		}
		m.axisDate = day
	}
	now := m.now()
	var cur *journal.Running
	if m.desktop {
		if snap := snapshotOf(st); snap != nil {
			if snap.At != nil {
				now = *snap.At
			}
			cur = snap.Current
		}
	} else {
		cur = st.Current
	}
	axis, err := journal.DaySegments(st, day, now, cur)
	if err != nil {
		m.axis = nil
		m.axisSummary = ""
		m.setAnalysisStatus(err.Error())
		return
	}
	m.axis = &axis
	end := math.Min(axis.End, math.Max(axis.Start, now))
	covered := 0.0
	for _, p := range axis.Parts {
		if p.Kind == "gap" {
			continue
		}
		lo := math.Max(axis.Start, p.From)
		hi := math.Min(end, p.To)
		if hi > lo {
			covered += hi - lo
		}
	}
	s := fmt.Sprintf("Zapisano %d min · %s", int(math.Round(axis.Covered/60000)), st.TimeZone)
	if end > axis.Start {
		s += fmt.Sprintf(" · pokrycie %d%%", int(math.Round(covered*100/(end-axis.Start))))
	}
	m.axisSummary = s
	if clearDetail {
		m.detailKind = ""
		m.detailRefs = nil
		m.detailIDs = nil
		m.detailClusterID = ""
		m.assignEntryID = ""
	}
	m.rebuildAIPageOptions()
}

func (m *Model) axisDateChanged(v string) {
	m.axisDate = v
	m.redrawAnalysis(true)
	m.dispatch("analysis")
}

// --- commit helper (js/analysis-ui.js commit) -----------------------------------

func (m *Model) analysisCommit(expectedRevision string, build func(journal.Collections) (journal.Collections, error), done func()) {
	m.withLock(func() {
		st := m.store.State
		if m.broken() || st.Revision != expectedRevision {
			m.clearAIPreview()
			m.redrawAnalysis(true)
			m.setAnalysisStatus("Dane zmieniły się. Przygotuj podgląd ponownie.")
			m.dispatch("analysis")
			m.dispatch("clusters")
			return
		}
		nextColl, err := build(st.Collections)
		if err != nil {
			m.showErrorText("Nie udało się wykonać zapisu. " + err.Error())
			return
		}
		next := st
		next.Collections = nextColl
		if !m.store.SaveState(next, false) {
			m.setAnalysisStatus("Zmiany nie zostały zapisane.")
			m.dispatch("analysis")
			return
		}
		m.clearAIPreview()
		m.redrawAnalysis(true)
		if done != nil {
			done()
		}
		m.dispatch("analysis")
		m.dispatch("clusters")
		m.dispatch("history")
	})
}

// --- detail selection (sources) -----------------------------------------------------

func (m *Model) selectPart(index int) {
	if m.axis == nil || index < 0 || index >= len(m.axis.Parts) {
		return
	}
	m.detailKind = "part"
	m.detailRefs = append([]journal.AxisRef{}, m.axis.Parts[index].IDs...)
	m.detailIDs = nil
	m.detailClusterID = ""
	m.assignEntryID = ""
	m.dispatch("analysis")
	m.deferAfterRender("analysis", func() { focusByID("axisDetail", false) })
}

func (m *Model) selectCluster(id string) {
	st := m.state()
	var cluster *journal.Cluster
	for i := range st.Collections.Clusters {
		if st.Collections.Clusters[i].ID == id {
			c := st.Collections.Clusters[i]
			cluster = &c
			break
		}
	}
	if cluster == nil {
		return
	}
	_, ids := journal.ClusterProfile(st, id)
	m.detailKind = "cluster"
	m.detailClusterID = id
	m.detailIDs = ids
	m.detailRefs = nil
	m.assignEntryID = ""
	m.clusterFormRevision = st.Revision
	m.clusterFormName = cluster.Name
	m.clusterFormColor = cluster.Color
	m.clusterFormAliases = strings.Join(cluster.Aliases, ", ")
	m.clusterFormStatus = cluster.Status
	if m.clusterFormStatus == "" {
		m.clusterFormStatus = "Aktywny"
	}
	m.clusterFormPinned = cluster.Pinned
	m.clusterFormParent = ""
	if cluster.ParentID != nil {
		m.clusterFormParent = *cluster.ParentID
	}
	m.dispatch("analysis")
	m.deferAfterRender("analysis", func() { focusByID("axisDetail", false) })
}

// currentAssignmentFor returns the effective assignment for an entry.
func (m *Model) currentAssignmentFor(entry journal.Entry) *journal.Assignment {
	st := m.state()
	for i := range st.Collections.Classifications {
		row := st.Collections.Classifications[i]
		if row.ID == entry.ID && journal.CurrentAssignment(&row, &entry) {
			r := row
			return &r
		}
	}
	return nil
}

func (m *Model) initAssignEditor(entry journal.Entry) {
	st := m.state()
	m.assignEntryID = entry.ID
	m.assignRevision = st.Revision
	m.assignChecks = map[string]bool{}
	for _, c := range st.Collections.Clusters {
		m.assignChecks[c.ID] = false
	}
	m.assignSegments = nil
	a := m.currentAssignmentFor(entry)
	if a == nil {
		return
	}
	for _, id := range a.ClusterIDs {
		m.assignChecks[id] = true
	}
	for _, seg := range a.Segments {
		m.assignSegments = append(m.assignSegments, segEdit{
			ClusterID: seg.ClusterID,
			FromSec:   strconv.FormatFloat((seg.From-entry.Start)/1000, 'f', -1, 64),
			ToSec:     strconv.FormatFloat((seg.To-entry.Start)/1000, 'f', -1, 64),
		})
	}
}

func (m *Model) addSegment() {
	st := m.state()
	clusterID := ""
	for _, c := range st.Collections.Clusters {
		if m.assignChecks[c.ID] {
			clusterID = c.ID
			break
		}
	}
	if clusterID == "" && len(st.Collections.Clusters) > 0 {
		clusterID = st.Collections.Clusters[0].ID
	}
	m.assignSegments = append(m.assignSegments, segEdit{ClusterID: clusterID})
	m.dispatch("analysis")
}

func (m *Model) removeSegment(index int) {
	if index < 0 || index >= len(m.assignSegments) {
		return
	}
	m.assignSegments = append(m.assignSegments[:index], m.assignSegments[index+1:]...)
	m.dispatch("analysis")
}

func splitComma(s string) []string {
	out := []string{}
	for _, part := range strings.Split(s, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// --- cluster CRUD ---------------------------------------------------------------------

type clusterRow struct {
	Cluster journal.Cluster
	Count   int
}

// clusterRows mirrors drawClusters(): pinned first, then Polish name
// order, filtered by the search query, with current-assignment counts.
func (m *Model) clusterRows() []clusterRow {
	st := m.state()
	query := strings.TrimSpace(journal.PLLower(m.clusterSearch))
	entries := map[string]journal.Entry{}
	for _, e := range st.Entries {
		entries[e.ID] = e
	}
	counts := map[string]int{}
	for i := range st.Collections.Classifications {
		a := st.Collections.Classifications[i]
		e, ok := entries[a.ID]
		if !ok || !journal.CurrentAssignment(&a, &e) {
			continue
		}
		for _, cid := range a.ClusterIDs {
			counts[cid]++
		}
	}
	clusters := append([]journal.Cluster{}, st.Collections.Clusters...)
	sort.SliceStable(clusters, func(i, j int) bool {
		if clusters[i].Pinned != clusters[j].Pinned {
			return clusters[i].Pinned
		}
		return journal.PLCompare(clusters[i].Name, clusters[j].Name) < 0
	})
	rows := []clusterRow{}
	for _, c := range clusters {
		if query != "" {
			match := strings.Contains(journal.PLLower(c.Name), query)
			if !match {
				for _, al := range c.Aliases {
					if strings.Contains(journal.PLLower(al), query) {
						match = true
						break
					}
				}
			}
			if !match {
				continue
			}
		}
		rows = append(rows, clusterRow{Cluster: c, Count: counts[c.ID]})
	}
	return rows
}

func (m *Model) addClusterClick() {
	name := inputValueByID("clusterName")
	if name == "" {
		name = m.newClusterName
	}
	name = strings.TrimSpace(name)
	if name == "" {
		m.setAnalysisStatus("Wpisz nazwę klastra.")
		m.dispatch("analysis")
		return
	}
	color := m.newClusterColor
	if v := inputValueByID("clusterColor"); v != "" {
		color = v
	}
	rev := m.state().Revision
	m.analysisCommit(rev, func(coll journal.Collections) (journal.Collections, error) {
		id := m.deps.NewUUID()
		c := journal.ReviseCluster(journal.Cluster{}, m.now(), m.deps.NewUUID(), func(c *journal.Cluster) {
			c.ID = id
			c.Name = name
			c.Color = color
		})
		coll.Clusters = append(coll.Clusters, c)
		return coll, nil
	}, func() {
		m.newClusterName = ""
		setInputValueByID("clusterName", "")
		m.setAnalysisStatus("Dodano klaster.")
	})
}

func (m *Model) saveClusterClick() {
	name := strings.TrimSpace(m.clusterFormName)
	if name == "" {
		return
	}
	st := m.state()
	var cluster *journal.Cluster
	for i := range st.Collections.Clusters {
		if st.Collections.Clusters[i].ID == m.detailClusterID {
			c := st.Collections.Clusters[i]
			cluster = &c
			break
		}
	}
	if cluster == nil {
		return
	}
	nextStatus := strings.TrimSpace(m.clusterFormStatus)
	if nextStatus == "" {
		nextStatus = "Aktywny"
	}
	curStatus := cluster.Status
	if curStatus == "" {
		curStatus = "Aktywny"
	}
	history := append([]journal.StatusEntry{}, cluster.StatusHistory...)
	if nextStatus != curStatus {
		history = append(history, journal.StatusEntry{At: m.now(), Status: nextStatus})
	}
	aliases := splitComma(m.clusterFormAliases)
	var parent *string
	if m.clusterFormParent != "" {
		parent = strPtr(m.clusterFormParent)
	}
	color := m.clusterFormColor
	pinned := m.clusterFormPinned
	clusterID := m.detailClusterID
	m.analysisCommit(m.clusterFormRevision, func(coll journal.Collections) (journal.Collections, error) {
		for i := range coll.Clusters {
			if coll.Clusters[i].ID == clusterID {
				coll.Clusters[i] = journal.ReviseCluster(coll.Clusters[i], m.now(), m.deps.NewUUID(), func(c *journal.Cluster) {
					c.Name = name
					c.Color = color
					c.Aliases = aliases
					c.Status = nextStatus
					c.StatusHistory = history
					c.ParentID = parent
					c.Pinned = pinned
				})
			}
		}
		return coll, nil
	}, func() {
		m.setAnalysisStatus("Zapisano klaster.")
	})
}

func (m *Model) saveAssignmentClick(entryID string) {
	st := m.state()
	entry, idx := findEntry(st, entryID)
	if idx < 0 {
		return
	}
	clusterIDs := []string{}
	for _, c := range st.Collections.Clusters {
		if m.assignChecks[c.ID] {
			clusterIDs = append(clusterIDs, c.ID)
		}
	}
	segs := []journal.Segment{}
	for _, se := range m.assignSegments {
		fv, err1 := strconv.ParseFloat(se.FromSec, 64)
		tv, err2 := strconv.ParseFloat(se.ToSec, 64)
		if se.FromSec == "" || se.ToSec == "" || err1 != nil || err2 != nil {
			m.setAnalysisStatus("Sprawdź granice odcinka.")
			m.dispatch("analysis")
			return
		}
		segs = append(segs, journal.Segment{
			ClusterID: se.ClusterID,
			From:      entry.Start + math.Round(fv*1000),
			To:        entry.Start + math.Round(tv*1000),
		})
	}
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].From < segs[j].From })
	if len(segs) > 0 && len(clusterIDs) < 2 {
		m.setAnalysisStatus("Do podziału czasu zaznacz co najmniej dwa klastry.")
		m.dispatch("analysis")
		return
	}
	inSet := map[string]bool{}
	for _, id := range clusterIDs {
		inSet[id] = true
	}
	for i, s := range segs {
		if !inSet[s.ClusterID] || s.From >= s.To || (i > 0 && s.From < segs[i-1].To) {
			m.setAnalysisStatus("Wybierz zaznaczony klaster i rozłączne odcinki o dodatniej długości.")
			m.dispatch("analysis")
			return
		}
	}
	kind := "unknown"
	if len(clusterIDs) > 1 {
		kind = "mixed"
	} else if len(clusterIDs) == 1 {
		kind = "single"
	}
	savedKind, savedRefs, savedIDs, savedCluster := m.detailKind, m.detailRefs, m.detailIDs, m.detailClusterID
	m.analysisCommit(m.assignRevision, func(coll journal.Collections) (journal.Collections, error) {
		var old journal.Assignment
		rows := []journal.Assignment{}
		for _, r := range coll.Classifications {
			if r.ID == entryID {
				old = r
			} else {
				rows = append(rows, r)
			}
		}
		row := journal.ReviseAssignment(old, m.now(), m.deps.NewUUID(), func(a *journal.Assignment) {
			a.ID = entryID
			a.EntryRevision = entry.RevisionID
			a.Kind = kind
			a.ClusterIDs = clusterIDs
			if len(segs) > 0 {
				a.Segments = segs
			} else {
				a.Segments = nil
			}
			a.Origin = "manual"
			a.BatchID = nil
			a.Reason = ""
			a.Quote = ""
		})
		rows = append(rows, row)
		coll.Classifications = rows
		return coll, nil
	}, func() {
		// JS re-renders the sources detail after saving.
		m.detailKind = savedKind
		m.detailRefs = savedRefs
		m.detailIDs = savedIDs
		m.detailClusterID = savedCluster
		if e, ok := func() (journal.Entry, bool) {
			ne, nidx := findEntry(m.state(), entryID)
			return ne, nidx >= 0
		}(); ok {
			m.initAssignEditor(e)
		}
	})
}

// --- AI classification round-trip -------------------------------------------------------

func (m *Model) rebuildAIPageOptions() {
	prior := m.aiPage
	opts := []aiPageOption{}
	n := len(m.state().Entries)
	for i := 0; i < n; i += journal.BatchSize {
		end := i + journal.BatchSize
		if end > n {
			end = n
		}
		opts = append(opts, aiPageOption{
			Value: strconv.Itoa(i / journal.BatchSize),
			Label: fmt.Sprintf("%d–%d", i+1, end),
		})
	}
	if len(opts) > 1 {
		opts = append([]aiPageOption{{Value: "-1", Label: "Cała historia · najpierw wspólny słownik"}}, opts...)
	}
	m.aiPageOptions = opts
	m.aiPage = prior
	found := false
	for _, o := range opts {
		if o.Value == prior {
			found = true
			break
		}
	}
	if !found {
		if len(opts) > 0 {
			m.aiPage = opts[0].Value
		} else {
			m.aiPage = ""
		}
	}
}

func (m *Model) aiPageChanged(v string) {
	m.aiPage = v
	m.clearAIPreview()
	m.dispatch("analysis")
}

func (m *Model) prepareAI() {
	st := m.state()
	rev := st.Revision
	pageStr := m.aiPage
	page, err := strconv.Atoi(pageStr)
	if err != nil {
		page = 0
	}
	reqJSON, batch, err := journal.MakeRequest(st, page, m.deps)
	if err != nil {
		m.setAnalysisStatus(err.Error())
		m.dispatch("analysis")
		return
	}
	if rev != m.state().Revision || pageStr != m.aiPage || !m.analysisOpen {
		m.setAnalysisStatus("Przygotuj aktualną partię.")
		m.dispatch("analysis")
		return
	}
	b := batch
	m.aiPendingBatch = &b
	m.aiRequestRevision = rev
	m.aiRequestText = reqJSON
	m.aiRequestPanelOpen = true
	m.dispatch("analysis")
	m.deferAfterRender("analysis", func() { setInputValueByID("requestText", reqJSON) })
}

func (m *Model) downloadBatchClick() {
	if m.aiPendingBatch == nil {
		return
	}
	batch := *m.aiPendingBatch
	reqText := m.aiRequestText
	rev := m.aiRequestRevision
	m.analysisCommit(rev, func(coll journal.Collections) (journal.Collections, error) {
		coll.AI = append(coll.AI, batch)
		return coll, nil
	}, func() {
		downloadJSONFile(reqText, "klastry-zadanie", m.now())
		m.setAnalysisStatus("Zapisano partię. Wczytaj odpowiedź swojego modelu.")
	})
}

func (m *Model) previewAI(text string) {
	pending := m.aiPendingBatch
	m.clearAIPreview()
	rev := m.state().Revision
	num := m.previewNumber
	var review *journal.ReviewResult
	var err error
	if pending != nil {
		review, err = journal.ReviewResponseForBatch(m.state(), *pending, text)
	} else {
		review, err = journal.ReviewResponse(m.state(), text)
	}
	if err != nil {
		m.setAnalysisStatus(err.Error())
		m.dispatch("analysis")
		return
	}
	if num != m.previewNumber {
		return
	}
	if m.state().Revision != rev || !m.analysisOpen {
		m.setAnalysisStatus("Dane zmieniły się. Powtórz podgląd.")
		m.dispatch("analysis")
		return
	}
	m.aiReview = review
	m.aiReviewRevision = rev
	m.aiChoices = map[string]string{}
	for _, cand := range review.Candidates {
		if cand.Blocked == "" {
			m.aiChoices[cand.Cluster.ID] = "accept"
		}
	}
	for _, row := range review.Rows {
		if row.Blocked == "" {
			m.aiChoices[row.Proposal.EntryID] = "accept"
		}
	}
	m.setAnalysisStatus(fmt.Sprintf("Pozycje do decyzji: %d", len(m.aiChoices)))
	m.dispatch("analysis")
}

func (m *Model) reviewAIClick() {
	text := inputValueByID("aiText")
	if text == "" {
		text = m.aiText
	}
	m.previewAI(text)
}

func (m *Model) aiFileChanged() {
	readFileByID("aiFile", func(text string, size int, ok bool) {
		if !ok {
			return
		}
		if size > 4000000 {
			m.setAnalysisStatus("Maksymalny rozmiar odpowiedzi to 4 MB.")
			m.dispatch("analysis")
			return
		}
		m.previewAI(text)
	})
}

func (m *Model) applyAIClick() {
	if m.aiReview == nil {
		return
	}
	review := m.aiReview
	choices := map[string]string{}
	for k, v := range m.aiChoices {
		choices[k] = v
	}
	rev := m.aiReviewRevision
	m.analysisCommit(rev, func(coll journal.Collections) (journal.Collections, error) {
		tmp := m.state()
		tmp.Collections = coll
		return journal.ApplyReview(tmp, review, choices, m.deps)
	}, func() {
		m.setAnalysisStatus("Zapisano decyzje.")
	})
}

func (m *Model) undoBatchClick(batchID string) {
	st := m.state()
	var batch *journal.Batch
	for i := range st.Collections.AI {
		if st.Collections.AI[i].ID == batchID {
			b := st.Collections.AI[i]
			batch = &b
			break
		}
	}
	if batch == nil {
		return
	}
	rev := st.Revision
	m.analysisCommit(rev, func(coll journal.Collections) (journal.Collections, error) {
		return journal.UndoBatch(coll, *batch, m.deps), nil
	}, func() {
		m.setAnalysisStatus("Cofnięto decyzje tej partii.")
	})
}

func (m *Model) decisionsExportClick() {
	downloadJSONFile(journal.EncodeDecisions(m.state(), m.now()), "decyzje-klastrow", m.now())
}
