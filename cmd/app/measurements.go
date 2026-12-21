package main

import (
	"math"
	"time"

	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// Timer actions: measure button, interval boundary, 500ms tick.

func (m *Model) kickTick(ctx app.Context) {
	if m.tickKicked {
		return
	}
	m.tickKicked = true
	var loop func(app.Context)
	loop = func(c app.Context) {
		if m.loaded && m.desktop {
			return
		}
		m.Tick()
		c.After(500*time.Millisecond, loop)
	}
	ctx.After(500*time.Millisecond, loop)
}

func (m *Model) Tick() {
	if !m.loaded || m.desktop {
		return
	}
	if m.metrics != nil {
		m.metrics.Flush()
	}
	now := m.now()
	dayKey := journal.FormatDate(now, localLoc())
	dayChanged := dayKey != m.lastTickDay
	if dayChanged {
		m.lastTickDay = dayKey
	}
	m.dispatch("timer")
	// JS updates #lastBackupStatus textContent directly to avoid
	// re-rendering the backup panel under the user.
	setTextByID("lastBackupStatus", m.lastBackupTextAt())
	m.dispatch("reminder")
	if dayChanged || m.state().Current != nil {
		m.dispatch("history")
	}
	m.swTickCount++
	if m.swTickCount%10 == 0 {
		m.pollSWWaiting()
	}
}

func (m *Model) measureClick() {
	m.withLock(func() {
		if m.store.Broken || m.desktop {
			return
		}
		st := m.store.State
		if st.Current != nil {
			m.boundaryLocked(st)
			return
		}
		now := m.now()
		st.Session = &journal.Session{Start: now}
		st.Current = &journal.Running{Start: now}
		m.store.State = st
		m.saveLocked()
		m.dispatchAll()
		m.syncWake()
	})
}

// boundaryLocked implements boundary() in js/app.js: close the running
// interval into a fresh entry and immediately start the next one.
func (m *Model) boundaryLocked(st journal.State) {
	endedAt := performanceNow()
	now := math.Max(m.now(), st.Current.Start)
	id := m.deps.NewUUID()
	entry := journal.ReviseEntry(journal.Entry{}, "", "", false, now, m.deps.NewUUID())
	entry.ID = id
	entry.Start = st.Current.Start
	entry.End = now
	st.Entries = append([]journal.Entry{entry}, st.Entries...)
	st.Editor = &id
	st.Current = &journal.Running{Start: now}
	m.store.State = st
	m.saveLocked()
	m.noteEntryID = id
	m.editorNote = ""
	m.dispatchAll()
	m.deferAfterRender("editor", func() {
		setInputValueByID("note", "")
		focusByID("note", false)
		scrollIntoViewByID("editor", "nearest")
	})
	m.syncWake()
	if !m.store.Broken && m.metrics != nil {
		m.metrics.BeginNote(id, endedAt)
	}
}
