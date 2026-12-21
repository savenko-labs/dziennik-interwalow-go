package main

import (
	"time"

	"dziennik-interwalow-go/internal/journal"
)

// Entry editing actions (open, note input, done, delete).

func (m *Model) editedEntry() (journal.Entry, bool) {
	st := m.state()
	if st.Editor == nil {
		return journal.Entry{}, false
	}
	e, idx := findEntry(st.Entries, *st.Editor)
	return e, idx >= 0
}

// spanEntry mirrors presentation.js span().
func spanEntry(e journal.Entry, loc *time.Location) string {
	s := journal.FormatDate(e.Start, loc) + " · " + journal.FormatTime(e.Start, loc) + " – "
	if journal.FormatDate(e.Start, loc) != journal.FormatDate(e.End, loc) {
		s += journal.FormatDate(e.End, loc) + " "
	}
	s += journal.FormatTime(e.End, loc) + " · " + journal.FormatDuration(e.End-e.Start)
	return s
}

func (m *Model) syncEditorNote() {
	if e, ok := m.editedEntry(); ok {
		m.editorNote = e.Note
	} else {
		m.editorNote = ""
	}
}

// --- loading (js/app.js bootstrap) ---------------------------------------------

// editorInput mirrors the note textarea handler in js/app.js. The value
// and timestamp are captured by the caller at input time, before the lock.
func (m *Model) editorInput(capturedID, value string, inputAt float64) {
	m.editorNote = value
	m.withLock(func() {
		if m.store.Broken || m.desktop {
			return
		}
		st := m.store.State
		e, idx := findEntry(st.Entries, capturedID)
		if idx < 0 {
			return
		}
		st.Entries[idx] = journal.ReviseEntry(e, value, e.Tag, e.Blocked, m.now(), m.deps.NewUUID())
		m.store.State = st
		m.saveLocked()
		if !m.store.Broken && m.metrics != nil {
			m.metrics.UpdateNote(capturedID, value, inputAt)
		}
		m.dispatch("history")
	})
}

func (m *Model) openEditor(id string) {
	m.withLock(func() {
		if m.store.Broken {
			return
		}
		st := m.store.State
		if _, idx := findEntry(st.Entries, id); idx < 0 {
			return
		}
		if m.metrics != nil {
			m.metrics.FinishNote("replaced")
			m.metrics.RecordMetric("action", "edit")
		}
		st.Editor = strPtr(id)
		m.store.State = st
		m.saveLocked()
		m.noteEntryID = id
		m.syncEditorNote()
		m.dispatch("history")
		m.dispatch("editor")
		m.deferAfterRender("editor", func() {
			if e, ok := m.editedEntry(); ok {
				setInputValueByID("note", e.Note)
			}
			focusByID("note", false)
			scrollIntoViewByID("editor", "nearest")
		})
	})
}

func (m *Model) doneClick() {
	m.withLock(func() {
		if m.store.Broken {
			return
		}
		if m.metrics != nil {
			m.metrics.FinishNote("done")
		}
		m.noteEntryID = ""
		st := m.store.State
		st.Editor = nil
		m.store.State = st
		m.saveLocked()
		m.editorNote = ""
		m.dispatch("editor")
		m.dispatch("history")
		m.deferAfterRender("editor", func() { focusByID("measure", true) })
	})
}

func (m *Model) deleteClick() {
	e, ok := m.editedEntry()
	if !ok {
		return
	}
	capturedID := e.ID
	text := spanEntry(e, localLoc()) + "\nNotatka zostanie usunięta. Pomiar trwającego interwału będzie kontynuowany."
	m.Ask("Usunąć ten wpis?", text, "Usuń wpis", func() {
		m.withLock(func() {
			if m.store.Broken || m.desktop {
				return
			}
			st := m.store.State
			_, idx := findEntry(st.Entries, capturedID)
			if idx < 0 {
				return
			}
			if m.metrics != nil {
				m.metrics.FinishNote("replaced")
				m.metrics.RecordMetric("action", "delete")
			}
			m.noteEntryID = ""
			if st.LocalTransfer == nil {
				st.LocalTransfer = &journal.LocalTransfer{}
			}
			st.LocalTransfer.Deleted = append(st.LocalTransfer.Deleted, capturedID)
			st.Entries = append(st.Entries[:idx:idx], st.Entries[idx+1:]...)
			st.Editor = nil
			m.store.State = st
			m.saveLocked()
			m.editorNote = ""
			m.dispatchAll()
			m.say("Wpis usunięty.")
		})
	})
}
