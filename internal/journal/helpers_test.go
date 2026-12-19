package journal

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// --- deterministic deps -------------------------------------------------------

func fixedDeps(now float64) Deps {
	counter := 0
	return Deps{
		Now: func() float64 { return now },
		NewUUID: func() string {
			counter++
			return fmt.Sprintf("00000000-0000-4000-8000-%012d", counter)
		},
		NewHexID: func(n int) string {
			out := make([]byte, n)
			for i := range out {
				out[i] = "0123456789abcdef"[(counter+i)%16]
			}
			counter++
			return string(out)
		},
	}
}

func testEntry(id string, start, end float64, note string) Entry {
	return UpgradeEntry(Entry{
		ID: id, Start: start, End: end, Note: note, Tag: "", Blocked: false,
	})
}

func parseMS(s string) float64 {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		panic(err)
	}
	return float64(t.UnixMilli())
}

func entryIDs(entries []Entry) []string {
	ids := make([]string, len(entries))
	for i, e := range entries {
		ids[i] = e.ID
	}
	return ids
}

func idsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func mustNoErr(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func mustErrContains(t *testing.T, err error, substr string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error containing %q, got nil", substr)
	}
	if !strings.Contains(err.Error(), substr) {
		t.Fatalf("expected error containing %q, got %q", substr, err.Error())
	}
}

// --- fake KV ------------------------------------------------------------------

type memKV struct {
	m       map[string]string
	failSet func(key, val string) error
	onSetOK func(m *memKV, key, val string)
}

func newMemKV(pairs ...string) *memKV {
	m := &memKV{m: map[string]string{}}
	for i := 0; i+1 < len(pairs); i += 2 {
		m.m[pairs[i]] = pairs[i+1]
	}
	return m
}

func (k *memKV) Get(key string) *string {
	v, ok := k.m[key]
	if !ok {
		return nil
	}
	cp := v
	return &cp
}

func (k *memKV) Set(key, value string) error {
	if k.failSet != nil {
		if err := k.failSet(key, value); err != nil {
			return err
		}
	}
	k.m[key] = value
	if k.onSetOK != nil {
		k.onSetOK(k, key, value)
	}
	return nil
}

func (k *memKV) Remove(key string) { delete(k.m, key) }

func (k *memKV) Keys() []string {
	keys := make([]string, 0, len(k.m))
	for key := range k.m {
		keys = append(keys, key)
	}
	return keys
}

func (k *memKV) snapshot() map[string]string {
	out := make(map[string]string, len(k.m))
	for key, v := range k.m {
		out[key] = v
	}
	return out
}

var errQuota = errors.New("QuotaExceededError: fake")

func newTestCluster(id string, deps Deps) Cluster {
	d := resolveDeps(deps)
	c := Cluster{ID: id, Name: id, Color: "#366bcd"}
	return stampFreshCluster(c, d)
}

func warsawLoc(t *testing.T) *time.Location {
	t.Helper()
	loc, err := LoadZone("Europe/Warsaw")
	mustNoErr(t, err)
	return loc
}
