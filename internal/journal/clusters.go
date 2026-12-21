package journal

import "encoding/json"

// Cluster, assignment and AI-batch types with their JSON conversions.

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
