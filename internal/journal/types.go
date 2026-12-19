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
func strPtrValue(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

// --- Domain types ------------------------------------------------------------

type Session struct {
	Start float64  `json:"start"`
	End   *float64 `json:"end"`
}

type Running struct {
	Start float64 `json:"start"`
}

type Entry struct {
	ID                 string                     `json:"id"`
	Start              float64                    `json:"start"`
	End                float64                    `json:"end"`
	Note               string                     `json:"note"`
	Tag                string                     `json:"tag"`
	Blocked            bool                       `json:"blocked"`
	RevisionID         string                     `json:"revisionId,omitempty"`
	PreviousRevisionID *string                    `json:"previousRevisionId"`
	UpdatedAt          *float64                   `json:"updatedAt,omitempty"`
	Extra              map[string]json.RawMessage `json:"-"`
}

var entryKnown = knownKeys("id", "start", "end", "note", "tag", "blocked", "revisionId", "previousRevisionId", "updatedAt")

func (e Entry) MarshalJSON() ([]byte, error) {
	type Alias Entry
	return marshalWithExtra((*Alias)(&e), e.Extra)
}

func (e *Entry) UnmarshalJSON(data []byte) error {
	type Alias Entry
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*e = Entry(a)
	e.Extra = extractExtra(data, entryKnown)
	return nil
}

type StatusEntry struct {
	At     float64                    `json:"at"`
	Status string                     `json:"status"`
	Extra  map[string]json.RawMessage `json:"-"`
}

var statusEntryKnown = knownKeys("at", "status")

func (s StatusEntry) MarshalJSON() ([]byte, error) {
	type Alias StatusEntry
	return marshalWithExtra((*Alias)(&s), s.Extra)
}

func (s *StatusEntry) UnmarshalJSON(data []byte) error {
	type Alias StatusEntry
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*s = StatusEntry(a)
	s.Extra = extractExtra(data, statusEntryKnown)
	return nil
}

type Cluster struct {
	ID                 string                     `json:"id"`
	RevisionID         string                     `json:"revisionId,omitempty"`
	PreviousRevisionID *string                    `json:"previousRevisionId,omitempty"`
	UpdatedAt          *float64                   `json:"updatedAt,omitempty"`
	Name               string                     `json:"name"`
	Color              string                     `json:"color"`
	ParentID           *string                    `json:"parentId,omitempty"`
	Aliases            []string                   `json:"aliases,omitempty"`
	Status             string                     `json:"status,omitempty"`
	StatusHistory      []StatusEntry              `json:"statusHistory,omitempty"`
	Pinned             bool                       `json:"pinned,omitempty"`
	Extra              map[string]json.RawMessage `json:"-"`
}

var clusterKnown = knownKeys("id", "revisionId", "previousRevisionId", "updatedAt", "name", "color", "parentId", "aliases", "status", "statusHistory", "pinned")

func (c Cluster) MarshalJSON() ([]byte, error) {
	type Alias Cluster
	return marshalWithExtra((*Alias)(&c), c.Extra)
}

func (c *Cluster) UnmarshalJSON(data []byte) error {
	type Alias Cluster
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*c = Cluster(a)
	c.Extra = extractExtra(data, clusterKnown)
	return nil
}

type Segment struct {
	ClusterID string  `json:"clusterId"`
	From      float64 `json:"from"`
	To        float64 `json:"to"`
}

type Assignment struct {
	ID                 string    `json:"id"`
	RevisionID         string    `json:"revisionId,omitempty"`
	PreviousRevisionID *string   `json:"previousRevisionId,omitempty"`
	UpdatedAt          *float64  `json:"updatedAt,omitempty"`
	EntryRevision      string    `json:"entryRevision,omitempty"`
	Origin             string    `json:"origin,omitempty"`
	Kind               string    `json:"kind,omitempty"`
	ClusterIDs         []string  `json:"clusterIds"`
	Segments           []Segment `json:"segments,omitempty"`
	SourceHash         string    `json:"sourceHash,omitempty"`
	Quote              string    `json:"quote,omitempty"`
	Reason             string    `json:"reason,omitempty"`
	// BatchID is a pointer so "absent" and a present id differ from JS null:
	// manual revisions leave it nil/omitted where JS writes null (deviation
	// accepted by the port contract; validation treats both as unset).
	BatchID *string                    `json:"batchId,omitempty"`
	Extra   map[string]json.RawMessage `json:"-"`
}

var assignmentKnown = knownKeys("id", "revisionId", "previousRevisionId", "updatedAt", "entryRevision", "origin", "kind", "clusterIds", "segments", "sourceHash", "quote", "reason", "batchId")

func (a Assignment) MarshalJSON() ([]byte, error) {
	type Alias Assignment
	cp := Alias(a)
	if cp.ClusterIDs == nil {
		cp.ClusterIDs = []string{}
	}
	return marshalWithExtra(&cp, a.Extra)
}

func (a *Assignment) UnmarshalJSON(data []byte) error {
	type Alias Assignment
	var al Alias
	if err := json.Unmarshal(data, &al); err != nil {
		return err
	}
	*a = Assignment(al)
	a.Extra = extractExtra(data, assignmentKnown)
	return nil
}

type BatchSource struct {
	EntryID    string `json:"entryId"`
	SourceHash string `json:"sourceHash"`
}

type UndoChange struct {
	ID         string      `json:"id"`
	RevisionID string      `json:"revisionId"`
	Before     *Assignment `json:"before"`
}

type Batch struct {
	ID                 string                     `json:"id"`
	RevisionID         string                     `json:"revisionId,omitempty"`
	PreviousRevisionID *string                    `json:"previousRevisionId,omitempty"`
	UpdatedAt          *float64                   `json:"updatedAt,omitempty"`
	DictionaryOnly     bool                       `json:"dictionaryOnly,omitempty"`
	Sources            []BatchSource              `json:"sources"`
	Decided            []string                   `json:"decided"`
	Status             string                     `json:"status"`
	Undo               []UndoChange               `json:"undo,omitempty"`
	Extra              map[string]json.RawMessage `json:"-"`
}

var batchKnown = knownKeys("id", "revisionId", "previousRevisionId", "updatedAt", "dictionaryOnly", "sources", "decided", "status", "undo")

func (b Batch) MarshalJSON() ([]byte, error) {
	type Alias Batch
	cp := Alias(b)
	if cp.Sources == nil {
		cp.Sources = []BatchSource{}
	}
	if cp.Decided == nil {
		cp.Decided = []string{}
	}
	return marshalWithExtra(&cp, b.Extra)
}

func (b *Batch) UnmarshalJSON(data []byte) error {
	type Alias Batch
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*b = Batch(a)
	b.Extra = extractExtra(data, batchKnown)
	return nil
}

type Collections struct {
	Clusters        []Cluster                  `json:"clusters,omitempty"`
	Classifications []Assignment               `json:"classifications,omitempty"`
	AI              []Batch                    `json:"ai,omitempty"`
	Extra           map[string]json.RawMessage `json:"-"`
}

var collectionsKnown = knownKeys("clusters", "classifications", "ai")

func (c Collections) MarshalJSON() ([]byte, error) {
	type Alias Collections
	return marshalWithExtra((*Alias)(&c), c.Extra)
}

func (c *Collections) UnmarshalJSON(data []byte) error {
	type Alias Collections
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*c = Collections(a)
	c.Extra = extractExtra(data, collectionsKnown)
	return nil
}

type ManifestItem struct {
	Name    string `json:"name"`
	Version int    `json:"version"`
	Key     string `json:"key"`
}

type Snapshot struct {
	Current *Running `json:"current"`
	Session *Session `json:"session"`
	// At is a pointer because JS snapshot.at can be null (when the source
	// lastBackupAt/exportedAt is null); nil marshals as null, never 0.
	At    *float64                   `json:"at"`
	Extra map[string]json.RawMessage `json:"-"`
}

var snapshotKnown = knownKeys("current", "session", "at")

func (s Snapshot) MarshalJSON() ([]byte, error) {
	type Alias Snapshot
	return marshalWithExtra((*Alias)(&s), s.Extra)
}

func (s *Snapshot) UnmarshalJSON(data []byte) error {
	type Alias Snapshot
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*s = Snapshot(a)
	s.Extra = extractExtra(data, snapshotKnown)
	return nil
}

type LocalTransfer struct {
	Deleted          []string                   `json:"deleted,omitempty"`
	Receipts         []string                   `json:"receipts,omitempty"`
	LastImportAt     *float64                   `json:"lastImportAt,omitempty"`
	AnalysisCopiedAt *float64                   `json:"analysisCopiedAt,omitempty"`
	BoundJournal     string                     `json:"boundJournal,omitempty"`
	Snapshot         *Snapshot                  `json:"snapshot,omitempty"`
	Extra            map[string]json.RawMessage `json:"-"`
}

var localTransferKnown = knownKeys("deleted", "receipts", "lastImportAt", "analysisCopiedAt", "boundJournal", "snapshot")

func (l LocalTransfer) MarshalJSON() ([]byte, error) {
	type Alias LocalTransfer
	return marshalWithExtra((*Alias)(&l), l.Extra)
}

func (l *LocalTransfer) UnmarshalJSON(data []byte) error {
	type Alias LocalTransfer
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*l = LocalTransfer(a)
	l.Extra = extractExtra(data, localTransferKnown)
	return nil
}

type State struct {
	SchemaVersion  int                        `json:"schemaVersion"`
	JournalID      string                     `json:"journalId"`
	Revision       string                     `json:"revision"`
	Manifest       []ManifestItem             `json:"manifest"`
	Collections    Collections                `json:"collections"`
	TimeZone       string                     `json:"timeZone"`
	Session        *Session                   `json:"session"`
	Current        *Running                   `json:"current"`
	Editor         *string                    `json:"editor"`
	Wake           bool                       `json:"wake"`
	Filter         string                     `json:"filter"`
	LastBackupAt   *float64                   `json:"lastBackupAt"`
	Entries        []Entry                    `json:"entries"`
	DeletedEntries []string                   `json:"deletedEntries,omitempty"`
	LocalTransfer  *LocalTransfer             `json:"localTransfer,omitempty"`
	Partial        bool                       `json:"partial,omitempty"`
	ExportRange    string                     `json:"exportRange,omitempty"`
	ExportedAt     *float64                   `json:"exportedAt,omitempty"`
	Format         string                     `json:"format,omitempty"`
	Events         []any                      `json:"events,omitempty"`
	Extra          map[string]json.RawMessage `json:"-"`
}

var stateKnown = knownKeys("schemaVersion", "journalId", "revision", "manifest", "collections", "timeZone", "session", "current", "editor", "wake", "filter", "lastBackupAt", "entries", "deletedEntries", "localTransfer", "partial", "exportRange", "exportedAt", "format", "events")

func (s State) MarshalJSON() ([]byte, error) {
	type Alias State
	cp := Alias(s)
	// JS state objects always carry arrays here; never emit null.
	if cp.Entries == nil {
		cp.Entries = []Entry{}
	}
	if cp.Manifest == nil {
		cp.Manifest = []ManifestItem{}
	}
	return marshalWithExtra(&cp, s.Extra)
}

func (s *State) UnmarshalJSON(data []byte) error {
	type Alias State
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*s = State(a)
	s.Extra = extractExtra(data, stateKnown)
	return nil
}

// --- conversions -------------------------------------------------------------

// StateFromGeneric converts a JSON-parsed generic object (UseNumber values)
// into a typed State via a JSON round-trip. Numbers above 2^53 lose integer
// precision exactly as in JS.
func StateFromGeneric(v map[string]any) (State, error) {
	b, err := marshalNoEscape(v)
	if err != nil {
		return State{}, err
	}
	var s State
	if err := json.Unmarshal(b, &s); err != nil {
		return State{}, err
	}
	if s.Entries == nil {
		s.Entries = []Entry{}
	}
	if s.Manifest == nil {
		s.Manifest = []ManifestItem{}
	}
	return s, nil
}

// GenericFromState converts a typed State to a generic object (UseNumber
// numbers, flattened Extra fields included).
func GenericFromState(s State) map[string]any {
	b, err := marshalNoEscape(s)
	if err != nil {
		return map[string]any{}
	}
	v, err := decodeJSONAny(string(b))
	if err != nil {
		return map[string]any{}
	}
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

// EntryFromGeneric converts a generic entry object into a typed Entry.
func EntryFromGeneric(m map[string]any) (Entry, error) {
	b, err := marshalNoEscape(m)
	if err != nil {
		return Entry{}, err
	}
	var e Entry
	if err := json.Unmarshal(b, &e); err != nil {
		return Entry{}, err
	}
	return e, nil
}

// GenericFromEntry converts a typed Entry into a generic object.
func GenericFromEntry(e Entry) map[string]any {
	b, err := marshalNoEscape(e)
	if err != nil {
		return map[string]any{}
	}
	v, err := decodeJSONAny(string(b))
	if err != nil {
		return map[string]any{}
	}
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

// AssignmentToObj converts a typed Assignment into a generic object.
func AssignmentToObj(a Assignment) map[string]any {
	b, err := marshalNoEscape(a)
	if err != nil {
		return map[string]any{}
	}
	v, err := decodeJSONAny(string(b))
	if err != nil {
		return map[string]any{}
	}
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

// AssignmentFromObj converts a generic object into a typed Assignment.
func AssignmentFromObj(m map[string]any) (Assignment, error) {
	b, err := marshalNoEscape(m)
	if err != nil {
		return Assignment{}, err
	}
	var a Assignment
	if err := json.Unmarshal(b, &a); err != nil {
		return Assignment{}, err
	}
	if a.ClusterIDs == nil {
		a.ClusterIDs = []string{}
	}
	return a, nil
}

// ClusterToObj converts a typed Cluster into a generic object.
func ClusterToObj(c Cluster) map[string]any {
	b, err := marshalNoEscape(c)
	if err != nil {
		return map[string]any{}
	}
	v, err := decodeJSONAny(string(b))
	if err != nil {
		return map[string]any{}
	}
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

// ClusterFromObj converts a generic object into a typed Cluster.
func ClusterFromObj(m map[string]any) (Cluster, error) {
	b, err := marshalNoEscape(m)
	if err != nil {
		return Cluster{}, err
	}
	var c Cluster
	if err := json.Unmarshal(b, &c); err != nil {
		return Cluster{}, err
	}
	return c, nil
}

func collectionsToGeneric(c Collections) map[string]any {
	b, err := marshalNoEscape(c)
	if err != nil {
		return map[string]any{}
	}
	v, err := decodeJSONAny(string(b))
	if err != nil {
		return map[string]any{}
	}
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

func collectionsFromGeneric(m map[string]any) (Collections, error) {
	if m == nil {
		return Collections{}, nil
	}
	b, err := marshalNoEscape(m)
	if err != nil {
		return Collections{}, err
	}
	var c Collections
	if err := json.Unmarshal(b, &c); err != nil {
		return Collections{}, err
	}
	return c, nil
}
