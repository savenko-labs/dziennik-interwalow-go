package journal

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// Schema and storage constants (js/migration.js, js/recovery.js, js/metrics.js).
const (
	SchemaVersion = 4
	MainKey       = "dziennik-interwalow-v1"
	CheckpointKey = "dziennik-interwalow-before-v4"
	EventsKey     = "dziennik-interwalow-events-v1"
	DeviceKey     = "dziennik-interwalow-device-v1"
	DataPrefix    = "dziennik-interwalow-data:"
)

// CollectionNames mirrors `names` in js/collections.js.
var CollectionNames = []string{"clusters", "classifications", "ai"}

// KVinit is the minimal key-value surface the domain needs from the browser
// (localStorage in JS). Get returns nil when the key is absent.
type KV interface {
	Get(key string) *string
	Set(key, value string) error
	Remove(key string)
	Keys() []string
}

// Deps injects time and id generation (crypto/Date.now in JS).
type Deps struct {
	Now      func() float64
	NewUUID  func() string
	NewHexID func(n int) string
}

func resolveDeps(d Deps) Deps {
	rd := RealDeps()
	if d.Now == nil {
		d.Now = rd.Now
	}
	if d.NewUUID == nil {
		d.NewUUID = rd.NewUUID
	}
	if d.NewHexID == nil {
		d.NewHexID = rd.NewHexID
	}
	return d
}

// RealDeps returns crypto/time-backed dependencies.
func RealDeps() Deps {
	return Deps{
		Now: func() float64 { return float64(time.Now().UnixMilli()) },
		NewUUID: func() string {
			var b [16]byte
			if _, err := rand.Read(b[:]); err != nil {
				n := time.Now().UnixNano()
				for i := range b {
					b[i] = byte(n >> (8 * (i % 8)))
				}
			}
			b[6] = (b[6] & 0x0f) | 0x40
			b[8] = (b[8] & 0x3f) | 0x80
			return fmt.Sprintf("%s-%s-%s-%s-%s",
				hex.EncodeToString(b[0:4]), hex.EncodeToString(b[4:6]),
				hex.EncodeToString(b[6:8]), hex.EncodeToString(b[8:10]),
				hex.EncodeToString(b[10:16]))
		},
		NewHexID: func(n int) string {
			if n <= 0 {
				return ""
			}
			b := make([]byte, (n+1)/2)
			if _, err := rand.Read(b); err != nil {
				v := time.Now().UnixNano()
				for i := range b {
					b[i] = byte(v >> (8 * (i % 8)))
				}
			}
			s := hex.EncodeToString(b)
			if len(s) > n {
				s = s[:n]
			}
			return s
		},
	}
}

// --- Extra (unknown-field) preservation ------------------------------------
//
// Like JS spread, unknown object fields survive round-trips. Types with an
// Extra field capture every key that is not a known field; on marshal the
// known fields win over Extra.

func marshalWithExtra(v any, extra map[string]json.RawMessage) ([]byte, error) {
	known, err := marshalNoEscape(v)
	if err != nil {
		return nil, err
	}
	if len(extra) == 0 {
		return known, nil
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(known, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]json.RawMessage{}
	}
	for k, raw := range extra {
		if _, exists := m[k]; !exists {
			cp := make(json.RawMessage, len(raw))
			copy(cp, raw)
			m[k] = cp
		}
	}
	return marshalNoEscape(m)
}

func extractExtra(data []byte, known map[string]bool) map[string]json.RawMessage {
	var rawMap map[string]json.RawMessage
	if err := json.Unmarshal(data, &rawMap); err != nil {
		return nil
	}
	var extra map[string]json.RawMessage
	for k, v := range rawMap {
		if known[k] {
			continue
		}
		if extra == nil {
			extra = map[string]json.RawMessage{}
		}
		cp := make(json.RawMessage, len(v))
		copy(cp, v)
		extra[k] = cp
	}
	return extra
}

func knownKeys(keys ...string) map[string]bool {
	m := make(map[string]bool, len(keys))
	for _, k := range keys {
		m[k] = true
	}
	return m
}

func copyExtra(e map[string]json.RawMessage) map[string]json.RawMessage {
	if e == nil {
		return nil
	}
	out := make(map[string]json.RawMessage, len(e))
	for k, v := range e {
		cp := make(json.RawMessage, len(v))
		copy(cp, v)
		out[k] = cp
	}
	return out
}

func deleteExtraKey(e map[string]json.RawMessage, keys ...string) map[string]json.RawMessage {
	if e == nil {
		return nil
	}
	out := copyExtra(e)
	for _, k := range keys {
		delete(out, k)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func float64Ptr(f float64) *float64 { v := f; return &v }
