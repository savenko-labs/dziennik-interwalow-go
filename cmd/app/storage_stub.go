//go:build !js

package main

import (
	"sort"
	"sync"

	"dziennik-interwalow-go/internal/journal"
)

// memKV is an in-memory journal.KV used by the native (generator) build.
// The generator never touches storage; this exists so the same Model code
// compiles and renders server-side without a browser.
type memKV struct {
	mu   sync.Mutex
	data map[string]string
}

func newMemKV() *memKV { return &memKV{data: map[string]string{}} }

func (m *memKV) Get(key string) *string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if v, ok := m.data[key]; ok {
		s := v
		return &s
	}
	return nil
}

func (m *memKV) Set(key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = value
	return nil
}

func (m *memKV) Remove(key string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
}

func (m *memKV) Keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	keys := make([]string, 0, len(m.data))
	for k := range m.data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// newKV returns the in-memory KV for non-browser builds.
func newKV() journal.KV { return newMemKV() }

// lockAvailable reports false off-browser: runWithLock runs directly.
func lockAvailable() bool { return false }

// runWithLock runs fn directly (no Web Locks off-browser).
func runWithLock(name string, fn func()) { fn() }
