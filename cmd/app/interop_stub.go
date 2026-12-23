//go:build !js

package main

import (
	"time"
)

// Browser interop stubs for the native (generator) build. The generator
// only renders components server-side; none of these run there, but the
// shared Model/UI code must compile without a browser.

func uaMobile() *bool { return nil }

func userAgent() string { return "" }

func displayMode() string { return "other" }

func documentVisible() bool { return true }

func performanceNow() float64 { return float64(time.Now().UnixNano()) / 1e6 }

// tzOffsetMinutes mirrors JS -getTimezoneOffset() using the local zone.
func tzOffsetMinutes(at float64) int {
	_, off := time.UnixMilli(int64(at)).In(time.Local).Zone()
	return off / 60
}

func downloadText(filename, content string) {}

func readFileByID(id string, cb func(text string, size int, ok bool)) { cb("", 0, false) }

func readDroppedText(cb func(text string, size int, ok bool)) { cb("", 0, false) }

func resetFileInput(id string) {}

func inputValueByID(id string) string { return "" }

func setInputValueByID(id, value string) {}

func setTextByID(id, text string) {}

func focusByID(id string, preventScroll bool) {}

func focusSelector(sel string, preventScroll bool) {}

func scrollIntoViewByID(id, block string) {}

func scrollIntoViewSelector(sel, block string) {}

func dialogIsOpen(id string) bool { return false }

func showModalByID(id string) {}

func closeDialogByID(id string) {}

func pushAnalysisHistory(m *Model, tab string, replace bool) {
	if !replace {
		m.analysisHistoryDepth++
	}
}

func stepBackAnalysisHistory(depth int) {}

func analysisHistoryTab() (string, int, bool) { return "", 0, false }

func deferShowModal(id string) {}

func deferCall(fn func()) { fn() }

func wakeLockSync(want bool) {}

const persistUnsupportedText = "Trwała pamięć: przeglądarka nie obsługuje tej funkcji."

func storagePersistStatus(cb func(string)) { cb(persistUnsupportedText) }

func registerServiceWorkerHooks(onReset func()) {}

func swPollWaiting(cb func(found bool)) { cb(false) }

func swApplyUpdate() {}

func reloadPage() {}

func setDesktopBodyClass(on bool) {}

func addStorageListener(cb func(key string, keyNull bool, newValueNull bool)) {}

func addVisibilityListener(cb func()) {}

func addPageHideListener(cb func()) {}

func addPageShowListener(cb func(persisted bool)) {}

func addOnlineListener(cb func()) {}

func addDropListener(cb func(hasFiles bool)) {}
