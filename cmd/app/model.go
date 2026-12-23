package main

import (
	"fmt"
	"strings"
	"time"

	"dziennik-interwalow-go/internal/journal"
	app "github.com/maxence-charriere/go-app/v11/pkg/app"
)

// Model holds the whole application state: the domain store plus every
// piece of ephemeral UI state that js/app.js, js/presentation.js,
// js/transfer-ui.js and js/analysis-ui.js keep in module variables or in
// the DOM. It contains no syscall/js imports so the native generator
// build can render it server-side; all browser access goes through the
// interop layer (interop_js.go / interop_stub.go).
type Model struct {
	store   *journal.Store
	kv      journal.KV
	deps    journal.Deps
	metrics *journal.MetricsStore
	device  journal.Device
	desktop bool
	loaded  bool
	// zeroState is rendered before Load() runs (static generation and the
	// first client paint).
	zeroState journal.State

	// --- ephemeral UI state (mirrors presentation.js / transfer-ui.js) ---
	message          string
	storageError     string
	showStorageError bool

	backupStatus    string
	persistenceText string

	importText   string
	importStatus string

	reviewOpen         bool
	reviewPlan         *journal.ImportPlan
	reviewPacket       *journal.BackupPacket
	reviewChoices      map[string]string
	reviewRecover      bool
	reviewBaselineJSON string
	reviewSummary      string

	sessionBaselineJSON string
	sessionViewOpen     bool
	sessionPacket       *journal.BackupPacket
	sessionVersions     []journal.Entry
	sessionChoices      map[string]string
	sessionSummary      string

	backupPanelOpen bool
	advancedOpen    bool
	exportRange     string
	editorNote      string
	noteEntryID     string
	dayOpen         map[float64]bool
	searchQuery     string
	lastTickDay     string
	tickKicked      bool
	swTickCount     int
	readSeq         int64

	// --- analysis (js/analysis-ui.js) ---
	analysisOpen         bool
	analysisHistoryDepth int
	analysisStatus       string
	axisDate             string
	axis                 *journal.AxisRange
	axisSummary          string
	clusterSearch        string
	newClusterName       string
	newClusterColor      string
	detailKind           string // "", "part", "cluster"
	detailRefs           []journal.AxisRef
	detailIDs            []string
	detailClusterID      string
	clusterFormRevision  string
	clusterFormName      string
	clusterFormColor     string
	clusterFormAliases   string
	clusterFormStatus    string
	clusterFormPinned    bool
	clusterFormParent    string
	assignEntryID        string
	assignChecks         map[string]bool
	assignSegments       []segEdit
	assignRevision       string

	// --- analytics hub tabs ---
	analysisTab     string // overview | day-detail | activities | progress
	hourMetric      string // intensity | novelty | progress
	selectedHour    int
	hourSelSet      bool
	expandedEntryID string // day tab expanded entry (cross-link target)
	activityQuery   string
	activityPeriod  string // week | month | all
	activityOffset  int
	expandedActivID string
	trendMode       string // week | month
	trendOffset     int
	trendShowPrev   bool
	progressMode    string // month | all
	progressOffset  int
	progressArea    string
	patternsKey     string // expanded "from->to" pattern, "" = none

	aiPage             string
	aiPageOptions      []aiPageOption
	aiRequestPanelOpen bool
	aiRequestText      string
	aiPendingBatch     *journal.Batch
	aiRequestRevision  string
	aiText             string
	aiReview           *journal.ReviewResult
	aiReviewRevision   string
	aiChoices          map[string]string
	previewNumber      int64

	confirm *confirmReq

	updateWaiting   bool
	updateRequested bool

	// stateEpoch increments whenever the state object is swapped
	// (load, import, clear, storage-change reload). It plays the role
	// of JS object identity (`state !== sourceState`) and guards the
	// export marker advance against state changed since the download.
	stateEpoch int64

	ctxs map[string]app.Context
}

type segEdit struct {
	ClusterID string
	FromSec   string
	ToSec     string
}

type aiPageOption struct {
	Value string
	Label string
}

const longIntervalMs = 8 * 60 * 60 * 1000 // presentation.js LONG_INTERVAL

const backupAgeMs = 7 * 24 * 60 * 60 * 1000

// NewModel creates an unloaded model. Load() must be called from
// Root.OnMount in the browser.
func NewModel() *Model {
	deps := journal.RealDeps()
	return &Model{
		deps:            deps,
		zeroState:       journal.FreshState(deps),
		persistenceText: "Sprawdzanie trwałości pamięci…",
		exportRange:     "all",
		newClusterColor: "#366bcd",
		dayOpen:         map[float64]bool{},
		reviewChoices:   map[string]string{},
		sessionChoices:  map[string]string{},
		assignChecks:    map[string]bool{},
		aiChoices:       map[string]string{},
		ctxs:            map[string]app.Context{},
	}
}

// --- small helpers ------------------------------------------------------------

func (m *Model) now() float64 { return m.deps.Now() }

func (m *Model) state() journal.State {
	if m.store != nil {
		return m.store.State
	}
	return m.zeroState
}

func (m *Model) broken() bool { return m.store != nil && m.store.Broken }

func (m *Model) futureData() bool { return m.store != nil && m.store.Future != nil }

func strPtr(s string) *string { return &s }

func floatPtr(f float64) *float64 { return &f }

// localLoc is the presentation zone: the browser's local time zone, as in
// js/time.js and js/presentation.js.
func localLoc() *time.Location { return time.Local }

func findEntry(entries []journal.Entry, id string) (journal.Entry, int) {
	for i := range entries {
		if entries[i].ID == id {
			return entries[i], i
		}
	}
	return journal.Entry{}, -1
}

func (m *Model) regCtx(name string, ctx app.Context) { m.ctxs[name] = ctx }

// dispatch flags a component (and, in go-app, its ancestors) for update.
func (m *Model) dispatch(name string) {
	if ctx, ok := m.ctxs[name]; ok {
		ctx.Dispatch(func(app.Context) {})
	}
}

// dispatchAll re-renders the whole tree (JS render()).
//
// go-app's Dispatch flags the dispatched component and its ancestors,
// never its descendants, so dispatching "root" alone leaves every child
// with its cached UI. Dispatch every registered component instead.
func (m *Model) dispatchAll() {
	names := make([]string, 0, len(m.ctxs))
	for name := range m.ctxs {
		names = append(names, name)
	}
	for _, name := range names {
		m.dispatch(name)
	}
}

// deferAfterRender runs fn after the named component's update cycle, for
// focus/showModal calls that must happen post-render.
func (m *Model) deferAfterRender(name string, fn func()) {
	if ctx, ok := m.ctxs[name]; ok {
		ctx.Defer(func(app.Context) { fn() })
		return
	}
	deferCall(fn)
}

// --- error/message mirrors (presentation.js) -----------------------------------

func (m *Model) showErrorText(msg string) {
	m.storageError = msg
	m.showStorageError = true
	m.dispatch("storageError")
}

func (m *Model) clearErrorUI() {
	m.showStorageError = false
	m.dispatch("storageError")
}

func (m *Model) say(msg string) {
	m.message = msg
	m.dispatch("message")
}

// --- write lock (js/storage.js withWriteLock) ----------------------------------

// storageUnchanged reports whether the stored main record still equals
// the one loaded into the store (JS loadedRaw comparison).
func (m *Model) storageUnchanged() bool {
	if m.store == nil || m.kv == nil {
		return true
	}
	raw := m.kv.Get(journal.MainKey)
	loaded := m.store.LoadedRaw
	if raw == nil || loaded == nil {
		return raw == nil && loaded == nil
	}
	return *raw == *loaded
}

// withLock runs action under the storage write lock. Before the action it
// performs the JS guard: if the record changed on disk in another tab, it
// reloads state, reports the blocked save and skips the action.
func (m *Model) withLock(action func()) { m.withLockMode(action, nil) }

// withLockMode additionally calls after(ran) once the lock cycle finished;
// ran is false when the storage-change guard blocked the action.
func (m *Model) withLockMode(action func(), after func(ran bool)) {
	run := func() {
		ran := false
		func() {
			defer func() {
				if r := recover(); r != nil {
					m.showErrorText("Nie udało się wykonać zapisu. " + fmt.Sprint(r))
				}
			}()
			if !m.storageUnchanged() {
				changed := false
				if m.store != nil {
					changed = m.store.ReadStorageChange()
				}
				if changed {
					m.stateEpoch++
					m.syncEditorNote()
				}
				m.dispatchAll()
				m.syncWake()
				m.showErrorText("Wczytano zmianę z innej karty. Sprawdź dane i powtórz czynność.")
				return
			}
			ran = true
			action()
		}()
		if after != nil {
			after(ran)
		}
	}
	runWithLock(journal.MainKey, run)
}

func (m *Model) saveLocked() bool {
	if m.store == nil {
		return false
	}
	return m.store.Save(m.store.State)
}

func (m *Model) Load() {
	if m.loaded {
		return
	}
	m.loaded = true
	m.kv = newKV()
	m.deps = journal.RealDeps()
	m.store = &journal.Store{
		KV:   m.kv,
		Deps: m.deps,
		ShowError: func(msg string) {
			m.storageError = msg
			m.showStorageError = true
			m.dispatch("storageError")
		},
		ClearError: func() {
			m.showStorageError = false
			m.dispatch("storageError")
		},
		OnBlockedSave: func() {
			m.dispatchAll()
			m.syncWake()
		},
		OnFutureData: func() {},
	}
	m.store.Load()
	m.device = journal.LoadDevice(m.kv, !m.store.Broken, uaMobile(), userAgent(), m.deps)
	m.desktop = m.device.Role == "desktop"
	setDesktopBodyClass(m.desktop)
	m.metrics = journal.NewMetricsStore(m.kv, m.deps, tzOffsetMinutes)
	m.metrics.SetDeviceID(m.device.DeviceID)
	m.store.Metrics = m.metrics
	if m.store.Future != nil {
		m.metrics.Suspend(true)
	}
	m.syncEditorNote()

	if m.store.NeedsMigration && !m.store.Broken {
		m.withLock(func() { m.store.Save(m.store.State) })
	} else if lockAvailable() {
		m.withLock(func() { m.store.CleanAfterLoad() })
	}

	m.trackVisibilityNow()
	m.registerBrowserListeners()
	m.requestPersistence()
	m.pollSWWaiting()
	m.syncWake()
	m.lastTickDay = journal.FormatDate(m.now(), localLoc())
	m.stateEpoch++
}

func (m *Model) trackVisibilityNow() {
	if m.metrics != nil {
		m.metrics.TrackVisibility(documentVisible(), displayMode(), m.now())
	}
}

func (m *Model) registerBrowserListeners() {
	addStorageListener(m.onStorageEvent)
	addVisibilityListener(func() { m.onVisibilityChange() })
	addPageHideListener(func() {
		if m.metrics != nil {
			m.metrics.Hide()
		}
	})
	addPageShowListener(func(bool) { m.onVisibilityChange() })
	addOnlineListener(func() { m.pollSWWaiting() })
	addDropListener(m.onDrop)
	registerServiceWorkerHooks(func() {
		m.updateRequested = false
		m.dispatch("appUpdate")
	})
}

func (m *Model) requestPersistence() {
	storagePersistStatus(func(status string) {
		m.persistenceText = status
		m.dispatch("backup")
	})
}

// --- visibility / wake / service worker ----------------------------------------

func (m *Model) onVisibilityChange() {
	if documentVisible() && m.state().Current != nil {
		m.dispatch("history")
	}
	m.Tick()
	m.syncWake()
	m.trackVisibilityNow()
}

// syncWake mirrors syncWake() in js/app.js.
func (m *Model) syncWake() {
	if m.store == nil {
		return
	}
	st := m.store.State
	want := !m.desktop && st.Wake && st.Current != nil && documentVisible()
	wakeLockSync(want)
}

func (m *Model) pollSWWaiting() {
	swPollWaiting(func(found bool) {
		if found != m.updateWaiting {
			m.updateWaiting = found
			m.dispatch("appUpdate")
		}
	})
}

func (m *Model) applyUpdateClick() {
	if m.updateRequested {
		return
	}
	m.updateRequested = true
	if m.metrics != nil {
		m.metrics.RecordMetric("action", "update")
	}
	swApplyUpdate()
	m.dispatch("appUpdate")
}

// --- storage events (js/app.js + js/analysis-ui.js listeners) ------------------

func (m *Model) onStorageEvent(key string, keyNull bool, newValueNull bool) {
	if !keyNull && key == journal.DeviceKey {
		reloadPage()
		return
	}
	eventsKey := !keyNull && key == journal.EventsKey
	if eventsKey || keyNull {
		if newValueNull && m.metrics != nil && m.metrics.LocalStorageEventMatchesRemoval() {
			m.metrics.DiscardPending()
		}
		if eventsKey {
			return
		}
	}
	if keyNull || key == journal.MainKey {
		m.handleMainStorageChange()
	}
}

func (m *Model) handleMainStorageChange() {
	if m.store == nil {
		return
	}
	changed := false
	func() {
		defer func() { _ = recover() }()
		changed = m.store.ReadStorageChange()
	}()
	if !changed {
		// Newer-schema data (already reported by the store) or unreadable
		// data: JS renders the blocked state instead of reloading.
		if m.store.Future == nil {
			m.storageError = "Dane zmieniły się w innej karcie i nie można ich odczytać. Otwórz stronę ponownie."
			m.showStorageError = true
		}
		if m.analysisOpen {
			m.closeAnalysisDialog()
		}
		m.dispatchAll()
		m.syncWake()
		return
	}
	m.stateEpoch++
	m.showStorageError = false
	m.syncEditorNote()
	if m.noteEntryID != "" && m.metrics != nil {
		editorID := ""
		if m.store.State.Editor != nil {
			editorID = *m.store.State.Editor
		}
		if m.noteEntryID != editorID {
			m.metrics.FinishNote("replaced")
			m.noteEntryID = ""
		}
	}
	if m.analysisOpen {
		m.clearAIPreview()
		m.redrawAnalysisCleared()
		m.setAnalysisStatus("Wczytano zmiany z innej karty.")
	}
	m.message = "Wczytano zmianę z drugiej karty. Używaj jednej karty do pomiaru."
	m.dispatchAll()
	m.syncWake()
}

// --- tick (js/presentation.js tick) ---------------------------------------------

func (m *Model) lastBackupTextAt() string {
	last := m.state().LastBackupAt
	if last == nil {
		return "Ostatnia kopia: brak."
	}
	return "Ostatnia kopia: " + journal.FormatDate(*last, localLoc()) + " " + journal.FormatTime(*last, localLoc())
}

// reminderState mirrors renderBackupReminder().
func (m *Model) reminderHidden(now float64) bool {
	last := m.state().LastBackupAt
	return m.desktop || m.broken() || (last != nil && now-*last <= backupAgeMs)
}

func (m *Model) reminderText() string {
	if m.state().LastBackupAt == nil {
		return "Brak kopii danych"
	}
	return "Ostatnia kopia ma ponad 7 dni"
}

// --- measure / editor (js/app.js) ------------------------------------------------

var sanitizeSelectorID = strings.NewReplacer("\\", "\\\\", "\"", "\\\"")

// showOriginal mirrors presentation.js showOriginal().
func (m *Model) showOriginal(entry journal.Entry) {
	if m.desktop {
		m.searchQuery = ""
		m.dispatch("atlas")
	}
	key := journal.MidnightMS(entry.Start, localLoc(), 0)
	m.dayOpen[key] = true
	m.dispatch("history")
	sel := "[data-source-id=\"" + sanitizeSelectorID.Replace(entry.ID) + "\"]"
	m.deferAfterRender("history", func() {
		focusSelector(sel, true)
		scrollIntoViewSelector(sel, "center")
	})
}

// isoStamp renders a timestamp like JS Date.toISOString() with ':' and
// '.' replaced by '-', for backup file names.
func isoStamp(now float64) string {
	t := time.UnixMilli(int64(now)).UTC()
	return strings.NewReplacer(":", "-", ".", "-").Replace(
		t.Format("2006-01-02T15:04:05.000Z"))
}

// downloadJSONFile mirrors transfer-ui.js jsonFile()+download().
func downloadJSONFile(text, label string, now float64) {
	downloadText(label+"-"+isoStamp(now)+".json", text)
}
