//go:build js && wasm

package main

import (
	"fmt"
	"syscall/js"

	"dziennik-interwalow-go/internal/journal"
)

// kvJS adapts window.localStorage to journal.KV for the browser build.
type kvJS struct{}

func (kvJS) Get(key string) (result *string) {
	defer func() {
		if recover() != nil {
			result = nil
		}
	}()
	v := js.Global().Get("localStorage").Call("getItem", key)
	if v.IsNull() || v.IsUndefined() {
		return nil
	}
	s := v.String()
	return &s
}

func (kvJS) Set(key, value string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			// JS throws DOMException (e.g. QuotaExceededError); its
			// string form contains the error name, which the domain
			// matches case-insensitively for "quota".
			err = fmt.Errorf("localStorage setItem failed: %v", r)
		}
	}()
	js.Global().Get("localStorage").Call("setItem", key, value)
	return nil
}

func (kvJS) Remove(key string) {
	defer func() { _ = recover() }()
	js.Global().Get("localStorage").Call("removeItem", key)
}

func (kvJS) Keys() (result []string) {
	defer func() {
		if recover() != nil {
			result = nil
		}
	}()
	ls := js.Global().Get("localStorage")
	n := ls.Get("length").Int()
	result = make([]string, 0, n)
	for i := 0; i < n; i++ {
		result = append(result, ls.Call("key", i).String())
	}
	return result
}

// newKV returns the browser localStorage-backed KV.
func newKV() journal.KV { return kvJS{} }

// --- Web Locks (js/storage.js withWriteLock) ---------------------------------
//
// navigator.locks.request(name, callback) grants the callback exclusive
// access under `name`; the browser resolves the returned promise with the
// callback's return value. All requests made from Go share one js.Func
// trampoline plus a FIFO queue: the callback pops and runs the oldest
// queued action, which preserves request order because the browser grants
// exclusive locks for a name in request order. When Web Locks are
// unavailable the action runs directly (the domain still guards writes by
// comparing the stored record with the loaded one).

var (
	lockQueue []func()
	lockFunc  js.Func
)

// lockAvailable reports whether navigator.locks can be used.
func lockAvailable() bool {
	locks := js.Global().Get("navigator").Get("locks")
	return !locks.IsUndefined() && !locks.IsNull() && !locks.Get("request").IsUndefined()
}

// runWithLock runs fn under the named Web Lock (or directly when locks are
// unavailable). fn executes on the JS callback goroutine later; callers
// must not assume synchronous completion when locks are present.
func runWithLock(name string, fn func()) {
	if !lockAvailable() {
		fn()
		return
	}
	if lockFunc.IsUndefined() {
		lockFunc = js.FuncOf(func(this js.Value, args []js.Value) any {
			if len(lockQueue) > 0 {
				next := lockQueue[0]
				lockQueue = lockQueue[1:]
				next()
			}
			return nil
		})
	}
	lockQueue = append(lockQueue, fn)
	js.Global().Get("navigator").Get("locks").Call("request", name, lockFunc)
}
