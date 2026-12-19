package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"

	"dziennik-interwalow-go/internal/journal"
)

// Transfer flows (js/transfer-ui.js): backup export with emergency manual
// copy, import preview/persist, and the desktop session view. All Polish
// strings mirror the JS originals exactly.

func marshalPretty(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
	return strings.TrimSuffix(buf.String(), "\n")
}

// journalForExport mirrors journalForExport() in js/transfer-ui.js: on
// desktop with a snapshot, export the snapshot's current/session.
func (m *Model) journalForExport(st journal.State) journal.State {
	if m.desktop && st.LocalTransfer != nil && st.LocalTransfer.Snapshot != nil {
		snap := st.LocalTransfer.Snapshot
		out := st
		out.Current = snap.Current
		out.Session = snap.Session
		out.Editor = nil
		return out
	}
	return st
}

func (m *Model) markerValue(st journal.State, rangeStr string) *float64 {
	if rangeStr == "all" {
		if st.LastBackupAt != nil {
			v := *st.LastBackupAt
			return &v
		}
		return nil
	}
	return analysisCopiedAt(st)
}

func (m *Model) setMarker(rangeStr string, at float64) {
	st := m.store.State
	if rangeStr == "all" {
		cur := 0.0
		if st.LastBackupAt != nil {
			cur = *st.LastBackupAt
		}
		st.LastBackupAt = floatPtr(maxf(cur, at))
	} else {
		if st.LocalTransfer == nil {
			st.LocalTransfer = &journal.LocalTransfer{}
		}
		cur := 0.0
		if st.LocalTransfer.AnalysisCopiedAt != nil {
			cur = *st.LocalTransfer.AnalysisCopiedAt
		}
		st.LocalTransfer.AnalysisCopiedAt = floatPtr(maxf(cur, at))
	}
	m.store.State = st
}

func (m *Model) restoreMarker(rangeStr string, prev *float64) {
	st := m.store.State
	if rangeStr == "all" {
		st.LastBackupAt = prev
	} else {
		if st.LocalTransfer == nil {
			st.LocalTransfer = &journal.LocalTransfer{}
		}
		st.LocalTransfer.AnalysisCopiedAt = prev
	}
	m.store.State = st
}

func maxf(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}

func (m *Model) clearEmergency() {
	m.pendingExport = nil
	m.backupText = ""
	m.backupSavedVisible = false
	m.manualOpen = false
}

// futureBackupText mirrors backupText() for the blocked-storage branches.
func (m *Model) futureBackupText() (string, string) {
	future := m.store.Future
	if future.Legacy {
		dec := json.NewDecoder(strings.NewReader(future.Raw))
		dec.UseNumber()
		var old map[string]any
		if err := dec.Decode(&old); err == nil && old != nil {
			byID := map[string]any{}
			order := []string{}
			add := func(ev any) {
				mm, ok := ev.(map[string]any)
				if !ok {
					return
				}
				id, _ := mm["id"].(string)
				if _, seen := byID[id]; !seen {
					order = append(order, id)
				}
				byID[id] = mm
			}
			for _, ev := range journal.ReadMetricArray(old["events"]) {
				add(ev)
			}
			if m.metrics != nil {
				for _, ev := range m.metrics.RawSnapshot() {
					add(ev)
				}
			}
			events := make([]any, 0, len(order))
			for _, id := range order {
				events = append(events, byID[id])
			}
			old["events"] = events
			return marshalPretty(old), ""
		}
		return future.Raw, ""
	}
	archive := journal.CaptureRecovery(m.kv)
	return marshalPretty(archive), strings.Join(archive.Issues, " ")
}

// exportJSON mirrors exportJson() in js/transfer-ui.js.
func (m *Model) exportJSON() {
	if m.store == nil {
		return
	}
	if m.broken() && !m.futureData() {
		return
	}
	if !m.broken() && m.metrics != nil {
		m.metrics.RecordMetric("action", "copy")
	}
	at := m.now()
	epoch := m.stateEpoch
	events := []any{}
	if m.exportLogs && m.metrics != nil {
		events = m.metrics.Snapshot()
	}

	var text, warning, label string
	effectiveRange := "all"
	if m.futureData() {
		text, warning = m.futureBackupText()
		label = "ratunkowa"
		if warning != "" {
			label = "ratunkowa-niepelna"
		}
	} else {
		st := m.store.State
		marker := analysisCopiedAt(st)
		effectiveRange = m.exportRange
		if effectiveRange == "since" && marker == nil {
			effectiveRange = "all"
		}
		j := m.journalForExport(st)
		if effectiveRange == "all" {
			text = journal.EncodeBackup(j, at, events)
			label = "dziennik"
		} else {
			t, ok := journal.EncodePartialBackup(j, effectiveRange, at, events, m.deps)
			if !ok {
				m.clearEmergency()
				m.backupStatus = "Brak wpisów w wybranym zakresie. Nic nie pobrano."
				m.dispatch("backup")
				return
			}
			text = t
			if effectiveRange == "day" {
				label = "dziennik-czesciowy-dzien"
			} else {
				label = "dziennik-czesciowy-od"
			}
		}
	}

	fileName := label + "-" + isoStamp(at) + ".json"
	m.backupStatus = ""
	downloadText(fileName, text)
	m.backupText = text

	if m.futureData() {
		m.pendingExport = nil
		m.backupSavedVisible = false
		parts := []string{}
		if warning != "" {
			parts = append(parts, "Kopia niepełna.", warning)
		}
		parts = append(parts, "Pobrano "+fileName+".")
		m.backupStatus = strings.Join(parts, " ")
		m.dispatch("backup")
		m.deferAfterRender("backup", func() { setInputValueByID("backupJson", text) })
		return
	}

	// From here on JS registers the pending emergency copy and persists
	// the range marker under the write lock.
	m.pendingExport = &pendingExport{at: at, effectiveRange: effectiveRange, epoch: epoch}
	m.backupSavedVisible = true
	m.deferAfterRender("backup", func() { setInputValueByID("backupJson", text) })
	prevMarker := m.markerValue(m.store.State, effectiveRange)
	saved := false
	m.withLockMode(func() {
		if m.stateEpoch != epoch || m.broken() {
			return
		}
		m.setMarker(effectiveRange, at)
		saved = m.saveLocked()
		if !saved {
			m.restoreMarker(effectiveRange, prevMarker)
		}
	}, func(ran bool) {
		if ran && saved {
			m.backupStatus = "Pobrano " + fileName + "."
			if effectiveRange != "all" {
				m.backupStatus += " To nie jest pełna kopia."
			}
			m.dispatchAll()
		} else {
			m.backupStatus = "Plik " + fileName + " został utworzony, ale nie udało się zapisać daty kopii."
			m.dispatch("backup")
			m.dispatch("reminder")
		}
	})
	m.dispatch("backup")
}

// backupSavedClick mirrors the backupSaved handler in js/transfer-ui.js.
func (m *Model) backupSavedClick() {
	p := m.pendingExport
	if p == nil {
		return
	}
	saved := false
	stateChanged := false
	m.withLockMode(func() {
		if m.stateEpoch != p.epoch || m.broken() {
			stateChanged = m.stateEpoch != p.epoch
			return
		}
		prev := m.markerValue(m.store.State, p.effectiveRange)
		m.setMarker(p.effectiveRange, p.at)
		saved = m.saveLocked()
		if !saved {
			m.restoreMarker(p.effectiveRange, prev)
		}
	}, func(ran bool) {
		switch {
		case ran && saved:
			m.clearEmergency()
			m.backupStatus = "Zapisanie kopii potwierdzone."
			m.dispatchAll()
		case stateChanged || (!ran && m.stateEpoch != p.epoch):
			m.backupStatus = "Dane zmieniły się od pobrania kopii. Pobierz kopię ponownie, a potem potwierdź jej zapisanie."
			m.dispatch("backup")
			m.dispatch("reminder")
		default:
			m.backupStatus = "Nie udało się zapisać daty kopii."
			m.dispatch("backup")
			m.dispatch("reminder")
		}
	})
}

// --- export option texts (js/transfer-ui.js + js/presentation.js) ---------------

func (m *Model) rangeHintText() string {
	st := m.state()
	marker := analysisCopiedAt(st)
	switch {
	case m.exportRange == "all":
		return "Ten plik odtwarza cały dziennik. Udana pełna kopia usuwa przypomnienie o zaległej kopii."
	case m.exportRange == "since" && marker == nil:
		return "Brak daty ostatniego częściowego pobrania: zostanie pobrana cała historia jako pełna kopia."
	default:
		return "Zostanie pobrany tylko wybrany zakres. To nie jest pełna kopia i nie usuwa przypomnienia o zaległej kopii."
	}
}

func (m *Model) sinceOptionLabel() string {
	marker := analysisCopiedAt(m.state())
	if marker == nil {
		return "Od ostatniego częściowego pobrania"
	}
	return fmt.Sprintf("Od ostatniego częściowego pobrania (%s %s)",
		journal.FormatDate(*marker, localLoc()), journal.FormatTime(*marker, localLoc())[:5])
}

func (m *Model) dayOptionLabel() string {
	selected := journal.SelectEntries(m.state(), "day", m.now(), analysisCopiedAt(m.state()), localLoc())
	if len(selected) == 0 {
		return "Ostatni dzień z nocą"
	}
	return fmt.Sprintf("Ostatni dzień z nocą (od %s %s)",
		journal.FormatDate(selected[0].Start, localLoc()), journal.FormatTime(selected[0].Start, localLoc())[:5])
}

func (m *Model) exportRangeChanged(value string) {
	m.exportRange = value
	m.clearEmergency()
	m.dispatch("backup")
}

func (m *Model) exportLogsChanged(checked bool) {
	m.exportLogs = checked
	m.clearEmergency()
	m.dispatch("backup")
}

// --- import preview / persist -----------------------------------------------------

func (m *Model) closeReview() {
	m.readSeq++
	m.reviewPacket = nil
	m.reviewPlan = nil
	m.reviewChoices = map[string]string{}
	m.reviewOpen = false
	m.reviewSummary = ""
	m.clearEmergency()
}

func (m *Model) beginPreview() (int64, bool) {
	if m.broken() {
		return 0, false
	}
	m.closeReview()
	seq := m.readSeq
	m.backupPanelOpen = true
	m.restorePanelOpen = true
	m.dispatch("backup")
	return seq, true
}

func (m *Model) partialNote(incoming journal.State) string {
	if !incoming.Partial {
		return ""
	}
	rangeLabel := "od ostatniego częściowego pobrania"
	if incoming.ExportRange == "day" {
		rangeLabel = "ostatni dzień z nocą"
	}
	s := " Plik jest częściowy (zakres: " + rangeLabel + ")."
	st := m.state()
	if len(st.Entries) == 0 && st.Current == nil {
		s += " Po imporcie dziennik będzie zawierał tylko zakres z tego pliku."
	}
	return s
}

func (m *Model) openReview(packet journal.BackupPacket) error {
	st := m.state()
	m.reviewPacket = &packet
	m.reviewBaselineJSON = baselineJSON(st)
	m.reviewChoices = map[string]string{}
	plan, err := journal.PlanImport(st, packet)
	if err != nil {
		return err
	}
	m.reviewPlan = &plan
	if plan.Repeated {
		m.reviewSummary = "Ten plik został już przyjęty."
	} else {
		total := len(plan.Conflicts) + len(plan.CollectionConflicts)
		s := fmt.Sprintf("W pliku: %d · nowe: %d · zmiany w kolekcjach: %d · konflikty: %d · wcześniej usunięte: %d",
			len(packet.Incoming.Entries), len(plan.Added), len(plan.CollectionChanges), total, plan.Skipped)
		if len(plan.Stale) > 0 {
			s += " · nieaktualne decyzje pominięte: " + strings.Join(plan.Stale, ", ")
		}
		s += m.partialNote(packet.Incoming)
		m.reviewSummary = s
	}
	m.reviewRecover = false
	m.reviewOpen = true
	m.dispatch("review")
	m.deferAfterRender("review", func() { focusByID("reviewTitle", false) })
	return nil
}

func (m *Model) finishPreview(seq int64, text string) {
	if seq != m.readSeq || m.broken() {
		return
	}
	packet, err := journal.DecodeBackup(text)
	if err != nil {
		m.importStatus = "Nie można otworzyć kopii. " + err.Error()
		m.dispatch("backup")
		return
	}
	m.importStatus = ""
	if err := m.openReview(packet); err != nil {
		m.importStatus = "Nie można otworzyć kopii. " + err.Error()
		m.dispatch("backup")
		return
	}
	m.dispatch("backup")
}

func (m *Model) importFileChanged() {
	seq, ok := m.beginPreview()
	if !ok {
		resetFileInput("importFile")
		return
	}
	readFileByID("importFile", func(text string, size int, readOK bool) {
		if !readOK {
			return
		}
		m.finishPreview(seq, text)
	})
}

func (m *Model) importPasteClick() {
	text := inputValueByID("importJson")
	if text == "" {
		text = m.importText
	}
	seq, ok := m.beginPreview()
	if !ok {
		return
	}
	m.finishPreview(seq, text)
}

func (m *Model) onDrop(hasFiles bool) {
	if !hasFiles {
		return
	}
	if m.sessionViewOpen || dialogIsOpen("sessionView") {
		return
	}
	seq, ok := m.beginPreview()
	if !ok {
		return
	}
	readDroppedText(func(text string, size int, readOK bool) {
		if readOK {
			m.finishPreview(seq, text)
		}
	})
}

func (m *Model) cancelReview() {
	m.closeReview()
	m.importStatus = "Anulowano import."
	m.dispatch("review")
	m.dispatch("backup")
}

func (m *Model) recoverHidden() bool {
	if m.reviewPacket == nil || m.reviewPlan == nil {
		return true
	}
	st := m.state()
	return m.desktop || m.reviewPacket.DecisionsOnly || m.reviewPacket.Incoming.Partial ||
		m.reviewPlan.Repeated || len(st.Entries) > 0 || st.Session != nil
}

func (m *Model) sessionOpenHidden() bool {
	return m.reviewPacket == nil || !m.desktop || m.reviewPacket.DecisionsOnly
}

func (m *Model) persistDisabled() bool {
	if m.reviewPlan == nil || m.reviewPlan.Repeated {
		return true
	}
	chosen := 0
	for _, c := range m.reviewPlan.Conflicts {
		if v, ok := m.reviewChoices[c.Local.ID]; ok && (v == "local" || v == "incoming") {
			chosen++
		}
	}
	for _, c := range m.reviewPlan.CollectionConflicts {
		if v, ok := m.reviewChoices[c.Key()]; ok && (v == "local" || v == "incoming") {
			chosen++
		}
	}
	return chosen != len(m.reviewPlan.Conflicts)+len(m.reviewPlan.CollectionConflicts)
}

func (m *Model) persistImport() {
	m.withLock(func() {
		if m.broken() || m.reviewPacket == nil {
			return
		}
		st := m.store.State
		if baselineJSON(st) != m.reviewBaselineJSON {
			m.importStatus = "Dane zmieniły się. Sprawdź ponownie podgląd."
			_ = m.openReview(*m.reviewPacket)
			m.dispatch("backup")
			return
		}
		recover := !m.recoverHidden() && m.reviewRecover
		next, err := journal.ResolveImport(st, *m.reviewPacket, m.reviewChoices, journal.ResolveOpts{
			Desktop: m.desktop,
			Recover: recover,
			At:      m.now(),
			Deps:    m.deps,
		})
		if err != nil {
			m.importStatus = err.Error()
			m.dispatch("backup")
			return
		}
		if m.reviewPlan != nil && m.reviewPlan.Repeated {
			return // JS: next === state, silent no-op
		}
		if !m.store.SaveState(next, false) {
			m.importStatus = "Nie udało się zatwierdzić importu."
			m.dispatch("backup")
			return
		}
		m.stateEpoch++
		if m.metrics != nil {
			m.metrics.QueueImported(m.reviewPacket.Events)
			m.metrics.FinishNote("replaced")
		}
		m.noteEntryID = ""
		m.closeReview()
		m.dispatchAll()
		m.syncWake()
		m.importStatus = "Zapisano import."
		m.dispatch("backup")
	})
}

// --- desktop session view -----------------------------------------------------------

func (m *Model) openSession() {
	if m.reviewPacket == nil || m.broken() {
		return
	}
	m.sessionBaselineJSON = m.reviewBaselineJSON
	sess := *m.reviewPacket
	sess.Incoming.Entries = append([]journal.Entry{}, m.reviewPacket.Incoming.Entries...)
	m.sessionPacket = &sess

	plan, err := journal.PlanImport(m.state(), *m.reviewPacket)
	if err != nil {
		return
	}
	alt := map[string]journal.EntryConflict{}
	for _, c := range plan.Conflicts {
		alt[c.Local.ID] = c
	}
	m.sessionChoices = map[string]string{}
	m.sessionVersions = make([]journal.Entry, len(sess.Incoming.Entries))
	for i, e := range sess.Incoming.Entries {
		v := e
		if c, ok := alt[e.ID]; ok {
			choice := m.reviewChoices[e.ID]
			if choice == "" {
				choice = "incoming"
			}
			m.sessionChoices[e.ID] = choice
			if choice == "local" {
				v = c.Local
			}
		}
		m.sessionVersions[i] = v
	}
	s := fmt.Sprintf("Wpisy z pliku: %d", len(sess.Incoming.Entries))
	if sess.Incoming.Current != nil {
		s += " · pomiar w chwili eksportu był aktywny."
	} else {
		s += "."
	}
	s += m.partialNote(sess.Incoming)
	m.sessionSummary = s
	m.sessionViewOpen = true
	m.dispatch("session")
	m.deferAfterRender("session", func() { showModalByID("sessionView") })
}

func (m *Model) sessionSetChoice(index int, choice string) {
	if m.sessionPacket == nil || index < 0 || index >= len(m.sessionVersions) {
		return
	}
	entryID := m.sessionPacket.Incoming.Entries[index].ID
	m.sessionChoices[entryID] = choice
	plan, err := journal.PlanImport(m.state(), *m.sessionPacket)
	if err == nil {
		for _, c := range plan.Conflicts {
			if c.Local.ID == entryID {
				if choice == "local" {
					m.sessionVersions[index] = c.Local
				} else {
					m.sessionVersions[index] = c.Incoming
				}
			}
		}
	}
	m.dispatch("session")
}

func (m *Model) sessionExport() {
	if m.sessionPacket == nil {
		return
	}
	exportState := m.sessionPacket.Incoming
	exportState.Entries = append([]journal.Entry{}, m.sessionVersions...)
	at := 0.0
	if exportState.LastBackupAt != nil {
		at = *exportState.LastBackupAt
	}
	text := journal.EncodeBackup(exportState, at, m.sessionPacket.Events)
	downloadJSONFile(text, "sesja", m.now())
}

func (m *Model) sessionPersist() {
	if m.reviewPacket == nil {
		return
	}
	preserved := map[string]string{}
	for k, v := range m.sessionChoices {
		preserved[k] = v
	}
	oldBaseline := m.sessionBaselineJSON
	packet := *m.reviewPacket
	closeDialogByID("sessionView") // close handler clears session state
	_ = m.openReview(packet)
	if baselineJSON(m.state()) == oldBaseline && m.reviewPlan != nil {
		for _, c := range m.reviewPlan.Conflicts {
			if side, ok := preserved[c.Local.ID]; ok {
				m.reviewChoices[c.Local.ID] = side
			}
		}
	}
	m.dispatch("review")
}

func (m *Model) sessionCloseClick() {
	closeDialogByID("sessionView")
	m.closeReview()
	m.importStatus = "Zamknięto sesję."
	m.dispatch("review")
	m.dispatch("backup")
}

// sessionClosed mirrors the dialog close listener: session data dropped.
func (m *Model) sessionClosed() {
	m.sessionViewOpen = false
	m.sessionPacket = nil
	m.sessionVersions = nil
	m.sessionChoices = map[string]string{}
}

func (m *Model) sessionEscaped() {
	m.closeReview()
	m.dispatch("review")
	m.dispatch("backup")
}
