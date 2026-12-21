package journal

import "encoding/json"

// Stored-state types (snapshot, local transfer, state) with conversions.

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
