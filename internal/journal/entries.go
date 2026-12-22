package journal

import "encoding/json"

// Entry and session value types with their JSON conversions.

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
	AI                 *EntryAI                   `json:"ai,omitempty"`
	Extra              map[string]json.RawMessage `json:"-"`
}

var entryKnown = knownKeys("id", "start", "end", "note", "tag", "blocked", "revisionId", "previousRevisionId", "updatedAt", "ai")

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
