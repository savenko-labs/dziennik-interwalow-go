//go:build js && wasm

package main

import (
	"syscall/js"
)

// Browser interop for the WASM build: thin wrappers over DOM / navigator
// APIs that go-app does not model (file download/read, wake lock,
// persistent storage, service worker registration, window events).
// Every js.FuncOf handed to JavaScript is kept alive in package state
// for the page lifetime; releasing them would free the Go callback
// while JS still holds the reference.

var keepFuncs []js.Func

func keepFunc(f js.Func) js.Func {
	keepFuncs = append(keepFuncs, f)
	return f
}

func jsWindow() js.Value      { return js.Global() }
func jsDoc() js.Value         { return js.Global().Get("document") }
func jsNav() js.Value         { return js.Global().Get("navigator") }
func byID(id string) js.Value { return jsDoc().Call("getElementById", id) }

func isAbsent(v js.Value) bool { return v.IsUndefined() || v.IsNull() }

func valueString(v js.Value) string {
	if isAbsent(v) {
		return ""
	}
	return v.String()
}

// --- environment probes ------------------------------------------------------

func uaMobile() *bool {
	data := jsNav().Get("userAgentData")
	if isAbsent(data) {
		return nil
	}
	m := data.Get("mobile")
	if m.Type() != js.TypeBoolean {
		return nil
	}
	b := m.Bool()
	return &b
}

func userAgent() string { return valueString(jsNav().Get("userAgent")) }

func displayMode() string {
	for _, mode := range []string{"standalone", "browser"} {
		m := jsWindow().Call("matchMedia", "(display-mode: "+mode+")")
		if !isAbsent(m) && m.Get("matches").Truthy() {
			return mode
		}
	}
	return "other"
}

func documentVisible() bool { return valueString(jsDoc().Get("visibilityState")) == "visible" }

func performanceNow() float64 {
	perf := jsWindow().Get("performance")
	if isAbsent(perf) {
		return 0
	}
	return perf.Call("now").Float()
}

// tzOffsetMinutes mirrors JS -new Date(at).getTimezoneOffset() (minutes
// east of UTC), as used by the metrics module.
func tzOffsetMinutes(at float64) int {
	d := jsWindow().Get("Date").New(at)
	return int(-d.Call("getTimezoneOffset").Float())
}

// --- downloads & file reading ------------------------------------------------

var revokeURLs []string
var revokeFunc js.Func

// downloadText downloads content as a file (Blob + temporary anchor,
// revoking the object URL after 30 s like js/transfer-ui.js download()).
func downloadText(filename, content string) {
	blob := jsWindow().Get("Blob").New(
		js.ValueOf([]any{content}),
		js.ValueOf(map[string]any{"type": "application/json"}),
	)
	href := jsWindow().Get("URL").Call("createObjectURL", blob).String()
	link := jsDoc().Call("createElement", "a")
	link.Set("href", href)
	link.Set("download", filename)
	jsDoc().Get("body").Call("appendChild", link)
	link.Call("click")
	link.Call("remove")

	revokeURLs = append(revokeURLs, href)
	if revokeFunc.IsUndefined() {
		revokeFunc = keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
			if len(revokeURLs) > 0 {
				url := revokeURLs[0]
				revokeURLs = revokeURLs[1:]
				jsWindow().Get("URL").Call("revokeObjectURL", url)
			}
			return nil
		}))
	}
	jsWindow().Call("setTimeout", revokeFunc, 30000)
}

// readFileByID reads the first selected file of the input #id as text and
// resets the input value immediately (like the JS onchange handlers).
func readFileByID(id string, cb func(text string, size int, ok bool)) {
	el := byID(id)
	if isAbsent(el) {
		cb("", 0, false)
		return
	}
	files := el.Get("files")
	if isAbsent(files) || files.Length() == 0 {
		el.Set("value", "")
		cb("", 0, false)
		return
	}
	// Capture the File before resetting: the FileList is live, so
	// clearing the input first would empty it.
	file := files.Index(0)
	el.Set("value", "")
	readFileValue(file, cb)
}

var droppedFile js.Value = js.Undefined()

// readDroppedText reads the file captured by the last drop event.
func readDroppedText(cb func(text string, size int, ok bool)) {
	if isAbsent(droppedFile) {
		cb("", 0, false)
		return
	}
	readFileValue(droppedFile, cb)
}

func readFileValue(file js.Value, cb func(text string, size int, ok bool)) {
	if isAbsent(file) {
		cb("", 0, false)
		return
	}
	size := 0
	if s := file.Get("size"); !isAbsent(s) {
		size = int(s.Float())
	}
	promise := file.Call("text")
	okFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		text := ""
		if len(args) > 0 {
			text = args[0].String()
		}
		cb(text, size, true)
		return nil
	}))
	errFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		cb("", size, false)
		return nil
	}))
	promise.Call("then", okFn, errFn)
}

func resetFileInput(id string) {
	if el := byID(id); !isAbsent(el) {
		el.Set("value", "")
	}
}

func inputValueByID(id string) string {
	el := byID(id)
	if isAbsent(el) {
		return ""
	}
	return valueString(el.Get("value"))
}

func setInputValueByID(id, value string) {
	if el := byID(id); !isAbsent(el) {
		el.Set("value", value)
	}
}

func setTextByID(id, text string) {
	if el := byID(id); !isAbsent(el) {
		el.Set("textContent", text)
	}
}

// --- focus, scroll, dialogs ---------------------------------------------------

func focusOptions(preventScroll bool) js.Value {
	return js.ValueOf(map[string]any{"preventScroll": preventScroll})
}

func focusByID(id string, preventScroll bool) {
	if el := byID(id); !isAbsent(el) {
		el.Call("focus", focusOptions(preventScroll))
	}
}

func focusSelector(sel string, preventScroll bool) {
	el := jsDoc().Call("querySelector", sel)
	if !isAbsent(el) {
		// Like JS showOriginal: make (possibly div) rows focusable.
		el.Set("tabIndex", -1)
		el.Call("focus", focusOptions(preventScroll))
	}
}

func scrollIntoViewByID(id, block string) {
	if el := byID(id); !isAbsent(el) {
		el.Call("scrollIntoView", js.ValueOf(map[string]any{"block": block}))
	}
}

func scrollIntoViewSelector(sel, block string) {
	el := jsDoc().Call("querySelector", sel)
	if !isAbsent(el) {
		el.Call("scrollIntoView", js.ValueOf(map[string]any{"block": block}))
	}
}

func dialogIsOpen(id string) bool {
	el := byID(id)
	return !isAbsent(el) && el.Get("open").Truthy()
}

func showModalByID(id string) {
	el := byID(id)
	if !isAbsent(el) && !el.Get("open").Truthy() {
		el.Call("showModal")
	}
}

func closeDialogByID(id string) {
	el := byID(id)
	if !isAbsent(el) && el.Get("open").Truthy() {
		el.Call("close")
	}
}

var analysisHistoryOwner *Model
var analysisPopstate js.Func

func pushAnalysisHistory(m *Model, tab string, replace bool) {
	history := jsWindow().Get("history")
	if replace {
		state := js.ValueOf(map[string]any{
			"__dziennikAnalysis": true,
			"tab":                tab,
			"depth":              m.analysisHistoryDepth,
		})
		history.Call("replaceState", state, "")
		return
	}
	m.analysisHistoryDepth++
	state := js.ValueOf(map[string]any{
		"__dziennikAnalysis": true,
		"tab":                tab,
		"depth":              m.analysisHistoryDepth,
	})
	history.Call("pushState", state, "")
	if analysisPopstate.IsUndefined() {
		analysisPopstate = keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
			if analysisHistoryOwner != nil {
				analysisHistoryOwner.analysisHistoryChanged()
			}
			return nil
		}))
		jsWindow().Call("addEventListener", "popstate", analysisPopstate)
	}
	analysisHistoryOwner = m
}

func stepBackAnalysisHistory(depth int) {
	if depth > 0 {
		jsWindow().Get("history").Call("go", -depth)
	}
}

func analysisHistoryTab() (string, int, bool) {
	state := jsWindow().Get("history").Get("state")
	if isAbsent(state) || state.Type() != js.TypeObject || !state.Get("__dziennikAnalysis").Truthy() {
		return "", 0, false
	}
	value := state.Get("depth")
	if value.Type() != js.TypeNumber {
		return "", 0, false
	}
	number := value.Float()
	if number < 1 || number > 2 || number != float64(int(number)) {
		return "", 0, false
	}
	depth := int(number)
	tab := ""
	if value := state.Get("tab"); value.Type() == js.TypeString {
		tab = value.String()
	}
	return tab, depth, true
}

// deferCall schedules fn after the current task (setTimeout 0), mirroring
// the synchronous DOM writes the JS code performs right after a render.
var (
	deferQueue []func()
	deferFunc  js.Func
)

func deferCall(fn func()) {
	deferQueue = append(deferQueue, fn)
	if deferFunc.IsUndefined() {
		deferFunc = keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
			if len(deferQueue) > 0 {
				next := deferQueue[0]
				deferQueue = deferQueue[1:]
				next()
			}
			return nil
		}))
	}
	jsWindow().Call("setTimeout", deferFunc, 0)
}

// deferShowModal shows #id on the next task if it is not open yet.
func deferShowModal(id string) {
	deferCall(func() { showModalByID(id) })
}

// --- wake lock (js/app.js syncWake) ------------------------------------------

var (
	wakeLockVal   js.Value = js.Undefined()
	wakePending   bool
	wakeRequested bool
)

// wakeLockSync acquires/releases the screen wake lock to match want.
func wakeLockSync(want bool) {
	wakeRequested = want
	wl := jsNav().Get("wakeLock")
	if isAbsent(wl) {
		return
	}
	if !want {
		if !isAbsent(wakeLockVal) {
			old := wakeLockVal
			wakeLockVal = js.Undefined()
			func() {
				defer func() { _ = recover() }()
				old.Call("release")
			}()
		}
		return
	}
	if !isAbsent(wakeLockVal) || wakePending {
		return
	}
	wakePending = true
	promise := wl.Call("request", "screen")
	okFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		wakePending = false
		if len(args) == 0 || isAbsent(args[0]) {
			return nil
		}
		lock := args[0]
		wakeLockVal = lock
		releaseFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
			if wakeLockVal.Equal(lock) {
				wakeLockVal = js.Undefined()
			}
			return nil
		}))
		lock.Call("addEventListener", "release", releaseFn)
		if !wakeRequested {
			wakeLockSync(false)
		}
		return nil
	}))
	errFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		wakePending = false
		return nil
	}))
	promise.Call("then", okFn, errFn)
}

// --- persistent storage status (js/app.js requestPersistentStorage) ----------

const (
	persistUnsupportedText = "Trwała pamięć: przeglądarka nie obsługuje tej funkcji."
	persistGrantedText     = "Trwała pamięć: tak."
	persistDeniedText      = "Trwała pamięć: nie — przeglądarka nie przyznała ochrony. Regularnie kopiuj dane."
	persistErrorText       = "Trwała pamięć: nie udało się sprawdzić ani uzyskać ochrony. Dane nadal zapisują się w localStorage."
)

func persistText(granted bool) string {
	if granted {
		return persistGrantedText
	}
	return persistDeniedText
}

// storagePersistStatus resolves the Polish status line and reports it via cb.
func storagePersistStatus(cb func(string)) {
	storage := jsNav().Get("storage")
	if isAbsent(storage) || storage.Get("persist").IsUndefined() {
		cb(persistUnsupportedText)
		return
	}
	errFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		cb(persistErrorText)
		return nil
	}))
	okFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		granted := len(args) > 0 && args[0].Truthy()
		if storage.Get("persisted").IsUndefined() {
			cb(persistText(granted))
			return nil
		}
		inner := storage.Call("persisted")
		innerOk := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
			cb(persistText(len(args) > 0 && args[0].Truthy()))
			return nil
		}))
		inner.Call("then", innerOk, errFn)
		return nil
	}))
	storage.Call("persist").Call("then", okFn, errFn)
}

// --- service worker update flow (js/update.js) --------------------------------

var (
	swRegistration js.Value = js.Undefined()
	swRequested    js.Value = js.Undefined()
	swResetCb      func()
	swHooksReady   bool
)

// registerServiceWorkerHooks installs the one-time controllerchange
// listener: once the user-confirmed update takes control, reload the page.
func registerServiceWorkerHooks(onReset func()) {
	swResetCb = onReset
	if swHooksReady {
		return
	}
	sw := jsNav().Get("serviceWorker")
	if isAbsent(sw) {
		return
	}
	swHooksReady = true
	fn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		if !isAbsent(swRequested) {
			controller := jsNav().Get("serviceWorker").Get("controller")
			if controller.Equal(swRequested) {
				reloadPage()
			}
		}
		return nil
	}))
	sw.Call("addEventListener", "controllerchange", fn)
}

// swPollWaiting reports whether an update is waiting (registration.waiting),
// refreshing the cached registration used by swApplyUpdate.
func swPollWaiting(cb func(found bool)) {
	sw := jsNav().Get("serviceWorker")
	if isAbsent(sw) {
		cb(false)
		return
	}
	promise := sw.Call("getRegistration")
	okFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) == 0 || isAbsent(args[0]) {
			cb(false)
			return nil
		}
		swRegistration = args[0]
		cb(!isAbsent(swRegistration.Get("waiting")))
		return nil
	}))
	errFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		cb(false)
		return nil
	}))
	promise.Call("then", okFn, errFn)
}

// swApplyUpdate posts SKIP_WAITING to the waiting worker (once).
func swApplyUpdate() {
	if isAbsent(swRegistration) || !isAbsent(swRequested) {
		return
	}
	waiting := swRegistration.Get("waiting")
	if isAbsent(waiting) {
		return
	}
	swRequested = waiting
	stateFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		if valueString(waiting.Get("state")) == "redundant" {
			swRequested = js.Undefined()
			if swResetCb != nil {
				swResetCb()
			}
		}
		return nil
	}))
	waiting.Call("addEventListener", "statechange", stateFn)
	waiting.Call("postMessage", "SKIP_WAITING")
}

func reloadPage() { jsWindow().Get("location").Call("reload") }

// setDesktopBodyClass toggles the "desktop" class on <body>
// (js/presentation.js render()).
func setDesktopBodyClass(on bool) {
	body := jsDoc().Get("body")
	if !isAbsent(body) {
		body.Get("classList").Call("toggle", "desktop", on)
	}
}

// --- window/document listeners -------------------------------------------------

// addStorageListener mirrors the window "storage" event: key is "" with
// keyNull=true when event.key is null (clear()).
func addStorageListener(cb func(key string, keyNull bool, newValueNull bool)) {
	fn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) == 0 {
			return nil
		}
		ev := args[0]
		key := ev.Get("key")
		keyNull := key.IsNull() || key.IsUndefined()
		ks := ""
		if !keyNull {
			ks = key.String()
		}
		nv := ev.Get("newValue")
		cb(ks, keyNull, nv.IsNull())
		return nil
	}))
	jsWindow().Call("addEventListener", "storage", fn)
}

func addVisibilityListener(cb func()) {
	fn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		cb()
		return nil
	}))
	jsDoc().Call("addEventListener", "visibilitychange", fn)
}

func addPageHideListener(cb func()) {
	fn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		cb()
		return nil
	}))
	jsWindow().Call("addEventListener", "pagehide", fn)
}

func addPageShowListener(cb func(persisted bool)) {
	fn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		persisted := len(args) > 0 && args[0].Get("persisted").Truthy()
		cb(persisted)
		return nil
	}))
	jsWindow().Call("addEventListener", "pageshow", fn)
}

func addOnlineListener(cb func()) {
	fn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		cb()
		return nil
	}))
	jsWindow().Call("addEventListener", "online", fn)
}

// addDropListener installs the dragover/drop handlers from
// js/transfer-ui.js: file drags are prevented globally, a drop captures
// the first file and reports hasFiles=true.
func addDropListener(cb func(hasFiles bool)) {
	overFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) == 0 {
			return nil
		}
		dt := args[0].Get("dataTransfer")
		if isAbsent(dt) {
			return nil
		}
		types := dt.Get("types")
		if isAbsent(types) {
			return nil
		}
		for i := 0; i < types.Length(); i++ {
			if types.Index(i).String() == "Files" {
				args[0].Call("preventDefault")
				break
			}
		}
		return nil
	}))
	jsWindow().Call("addEventListener", "dragover", overFn)

	dropFn := keepFunc(js.FuncOf(func(this js.Value, args []js.Value) any {
		if len(args) == 0 {
			cb(false)
			return nil
		}
		ev := args[0]
		dt := ev.Get("dataTransfer")
		if isAbsent(dt) {
			cb(false)
			return nil
		}
		files := dt.Get("files")
		if isAbsent(files) || files.Length() == 0 {
			cb(false)
			return nil
		}
		ev.Call("preventDefault")
		droppedFile = files.Index(0)
		cb(true)
		return nil
	}))
	jsWindow().Call("addEventListener", "drop", dropFn)
}
