package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// Atlas logic: day axis redraw, cluster/assignment editing, commits.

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
	m.ensureTabDefaults()
	m.analysisTab = "overview"
	if m.desktop {
		m.analysisTab = "day"
	}
	if m.expandedEntryID == "" {
		m.hourSelSet = false
	}
	m.redrawAnalysisCleared()
	m.analysisOpen = true
	if !m.desktop {
		m.analysisHistoryDepth = 0
		pushAnalysisHistory(m, m.analysisTab, false)
	}
	m.dispatch("analysis")
	m.dispatch("clusters")
	m.deferAfterRender("analysis", func() { showModalByID("analysis") })
}

// closeAnalysisDialog returns through the history entries owned by the
// analytics screen so browser Back and the explicit close stay synchronized.
func (m *Model) closeAnalysisDialog() {
	if !m.desktop && m.analysisHistoryDepth > 0 {
		stepBackAnalysisHistory(m.analysisHistoryDepth)
		return
	}
	closeDialogByID("analysis")
}

func (m *Model) analysisHistoryChanged() {
	tab, depth, inside := analysisHistoryTab()
	if !inside {
		m.analysisHistoryDepth = 0
		if dialogIsOpen("analysis") {
			closeDialogByID("analysis")
		} else {
			m.analysisClosed()
		}
		return
	}
	m.analysisHistoryDepth = depth
	if tab == "" {
		tab = "overview"
	}
	m.analysisTab = tab
	m.analysisOpen = true
	m.dispatch("analysis")
	m.deferAfterRender("analysis", func() { showModalByID("analysis") })
}

func (m *Model) backFromDayDetail() {
	if !m.desktop && m.analysisHistoryDepth > 1 {
		stepBackAnalysisHistory(1)
		return
	}
	m.analysisTab = "overview"
	m.dispatch("analysis")
}

func (m *Model) analysisCancel(e app.Event) {
	e.PreventDefault()
	if !m.desktop && m.analysisHistoryDepth > 0 {
		if m.analysisTab == "day-detail" && m.analysisHistoryDepth > 1 {
			stepBackAnalysisHistory(1)
		} else {
			m.closeAnalysisDialog()
		}
		return
	}
	m.closeAnalysisDialog()
}

func (m *Model) analysisClosed() {
	m.analysisOpen = false
	m.analysisHistoryDepth = 0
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
			m.redrawAnalysis()
			m.dispatch("analysis")
		}
		c.After(60*time.Second, loop)
	}
	ctx.After(60*time.Second, loop)
}

// redrawAnalysis recomputes the day axis and the AI page options,
// keeping the current detail selection.
func (m *Model) redrawAnalysis() {
	if !m.computeAnalysisAxis() {
		return
	}
	m.rebuildAIPageOptions()
}

// redrawAnalysisCleared is redrawAnalysis plus clearing the detail
// selection. The clear runs only after a successful recompute, never on
// the DaySegments error path.
func (m *Model) redrawAnalysisCleared() {
	if !m.computeAnalysisAxis() {
		return
	}
	m.clearAnalysisDetail()
	m.rebuildAIPageOptions()
}

// clearAnalysisDetail empties the axis detail selection (part/cluster
// detail, assignment editor target).
func (m *Model) clearAnalysisDetail() {
	m.detailKind = ""
	m.detailRefs = nil
	m.detailIDs = nil
	m.detailClusterID = ""
	m.assignEntryID = ""
}

// computeAnalysisAxis recomputes m.axis and m.axisSummary for m.axisDate.
// It reports false when DaySegments fails: the axis is cleared and the
// status shows the error.
func (m *Model) computeAnalysisAxis() bool {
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
		return false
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
	return true
}

func (m *Model) axisDateChanged(v string) {
	m.axisDate = v
	m.redrawAnalysisCleared()
	m.dispatch("analysis")
}

// --- commit helper (js/analysis-ui.js commit) -----------------------------------

// analysisRevisionStale reports whether the revision captured when the
// user started editing no longer matches the locked state (or the store
// is broken). On the stale path it clears the AI preview, redraws with
// cleared detail, sets the status and refreshes the views; the caller
// must then skip building and saving. Call it inside withLock.
func (m *Model) analysisRevisionStale(expectedRevision string) bool {
	if !m.broken() && m.store.State.Revision == expectedRevision {
		return false
	}
	m.clearAIPreview()
	m.redrawAnalysisCleared()
	m.setAnalysisStatus("Dane zmieniły się. Przygotuj podgląd ponownie.")
	m.dispatch("analysis")
	m.dispatch("clusters")
	return true
}

// saveAnalysisCollections persists a collections value built inside the
// write lock. On failure it sets the status and refreshes only the
// analysis view. On success the tail order is fixed: clear the AI
// preview, redraw with cleared detail, run done, then refresh the
// analysis/clusters/history views. done therefore runs after the redraw
// cleared the detail, and may restore detail fields it captured before
// the commit (manual assignment) or use text captured before the commit
// (batch download).
func (m *Model) saveAnalysisCollections(nextColl journal.Collections, done func()) bool {
	next := m.store.State
	next.Collections = nextColl
	if !m.store.Save(next) {
		m.setAnalysisStatus("Zmiany nie zostały zapisane.")
		m.dispatch("analysis")
		return false
	}
	m.clearAIPreview()
	m.redrawAnalysisCleared()
	if done != nil {
		done()
	}
	m.dispatch("analysis")
	m.dispatch("clusters")
	m.dispatch("history")
	return true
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
	m.withLock(func() {
		if m.analysisRevisionStale(rev) {
			return
		}
		id := m.deps.NewUUID()
		c := journal.ReviseCluster(journal.Cluster{}, m.now(), m.deps.NewUUID(), func(c *journal.Cluster) {
			c.ID = id
			c.Name = name
			c.Color = color
		})
		coll := m.store.State.Collections
		coll.Clusters = append(coll.Clusters, c)
		m.saveAnalysisCollections(coll, func() {
			m.newClusterName = ""
			setInputValueByID("clusterName", "")
			m.setAnalysisStatus("Dodano klaster.")
		})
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
	rev := m.clusterFormRevision
	m.withLock(func() {
		if m.analysisRevisionStale(rev) {
			return
		}
		coll := m.store.State.Collections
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
		m.saveAnalysisCollections(coll, func() {
			m.setAnalysisStatus("Zapisano klaster.")
		})
	})
}

func (m *Model) saveAssignmentClick(entryID string) {
	st := m.state()
	entry, idx := findEntry(st.Entries, entryID)
	if idx < 0 {
		return
	}
	clusterIDs := []string{}
	for _, c := range st.Collections.Clusters {
		if m.assignChecks[c.ID] {
			clusterIDs = append(clusterIDs, c.ID)
		}
	}
	segs, kind, errText := parseAssignmentSegments(entry, clusterIDs, m.assignSegments)
	if errText != "" {
		m.setAnalysisStatus(errText)
		m.dispatch("analysis")
		return
	}
	savedKind, savedRefs, savedIDs, savedCluster := m.detailKind, m.detailRefs, m.detailIDs, m.detailClusterID
	rev := m.assignRevision
	m.withLock(func() {
		if m.analysisRevisionStale(rev) {
			return
		}
		coll := m.store.State.Collections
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
		m.saveAnalysisCollections(coll, func() {
			// JS re-renders the sources detail after saving: restore the
			// detail the redraw cleared, then re-init the editor.
			m.detailKind = savedKind
			m.detailRefs = savedRefs
			m.detailIDs = savedIDs
			m.detailClusterID = savedCluster
			if e, idx := findEntry(m.state().Entries, entryID); idx >= 0 {
				m.initAssignEditor(e)
			}
		})
	})
}

// parseAssignmentSegments converts the segment editor rows (seconds since
// the entry start) into validated segments against the checked clusters
// and derives the assignment kind. On failure it returns the user-facing
// status text; the caller only reports it.
func parseAssignmentSegments(entry journal.Entry, clusterIDs []string, edits []segEdit) (segs []journal.Segment, kind string, errText string) {
	segs = []journal.Segment{}
	for _, se := range edits {
		fv, err1 := strconv.ParseFloat(se.FromSec, 64)
		tv, err2 := strconv.ParseFloat(se.ToSec, 64)
		if se.FromSec == "" || se.ToSec == "" || err1 != nil || err2 != nil {
			return nil, "", "Sprawdź granice odcinka."
		}
		segs = append(segs, journal.Segment{
			ClusterID: se.ClusterID,
			From:      entry.Start + math.Round(fv*1000),
			To:        entry.Start + math.Round(tv*1000),
		})
	}
	sort.SliceStable(segs, func(i, j int) bool { return segs[i].From < segs[j].From })
	if len(segs) > 0 && len(clusterIDs) < 2 {
		return nil, "", "Do podziału czasu zaznacz co najmniej dwa klastry."
	}
	inSet := map[string]bool{}
	for _, id := range clusterIDs {
		inSet[id] = true
	}
	for i, s := range segs {
		if !inSet[s.ClusterID] || s.From >= s.To || (i > 0 && s.From < segs[i-1].To) {
			return nil, "", "Wybierz zaznaczony klaster i rozłączne odcinki o dodatniej długości."
		}
	}
	kind = "unknown"
	if len(clusterIDs) > 1 {
		kind = "mixed"
	} else if len(clusterIDs) == 1 {
		kind = "single"
	}
	return segs, kind, ""
}
