package journal

import (
	"encoding/json"
	"strings"
	"testing"
)

// extraRoundTrip unmarshals input into T, returns its Extra map, and
// marshals the value back to JSON.
func extraRoundTrip[T any](input []byte, extraOf func(T) map[string]json.RawMessage) (map[string]json.RawMessage, []byte, error) {
	var v T
	if err := json.Unmarshal(input, &v); err != nil {
		return nil, nil, err
	}
	out, err := json.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	return extraOf(v), out, nil
}

func TestExtraRoundTripAllTypes(t *testing.T) {
	cases := []struct {
		name      string
		input     string
		roundTrip func([]byte) (map[string]json.RawMessage, []byte, error)
	}{
		{
			name:  "Entry",
			input: `{"id":"e1","start":1,"end":2,"note":"n","tag":"","blocked":false,"futureField":{"z":[1,2]}}`,
			roundTrip: func(b []byte) (map[string]json.RawMessage, []byte, error) {
				return extraRoundTrip[Entry](b, func(v Entry) map[string]json.RawMessage { return v.Extra })
			},
		},
		{
			name:  "StatusEntry",
			input: `{"at":1,"status":"active","futureField":[1,2,3]}`,
			roundTrip: func(b []byte) (map[string]json.RawMessage, []byte, error) {
				return extraRoundTrip[StatusEntry](b, func(v StatusEntry) map[string]json.RawMessage { return v.Extra })
			},
		},
		{
			name:  "Cluster",
			input: `{"id":"c1","name":"Cluster","color":"#366bcd","futureField":"x"}`,
			roundTrip: func(b []byte) (map[string]json.RawMessage, []byte, error) {
				return extraRoundTrip[Cluster](b, func(v Cluster) map[string]json.RawMessage { return v.Extra })
			},
		},
		{
			name:  "Assignment",
			input: `{"id":"a1","clusterIds":["c1"],"futureField":true}`,
			roundTrip: func(b []byte) (map[string]json.RawMessage, []byte, error) {
				return extraRoundTrip[Assignment](b, func(v Assignment) map[string]json.RawMessage { return v.Extra })
			},
		},
		{
			name:  "Batch",
			input: `{"id":"b1","sources":[],"decided":[],"status":"pending","futureField":42}`,
			roundTrip: func(b []byte) (map[string]json.RawMessage, []byte, error) {
				return extraRoundTrip[Batch](b, func(v Batch) map[string]json.RawMessage { return v.Extra })
			},
		},
		{
			name:  "Collections",
			input: `{"clusters":[],"futureField":{"nested":true}}`,
			roundTrip: func(b []byte) (map[string]json.RawMessage, []byte, error) {
				return extraRoundTrip[Collections](b, func(v Collections) map[string]json.RawMessage { return v.Extra })
			},
		},
		{
			name:  "Snapshot",
			input: `{"current":null,"session":null,"at":null,"futureField":"snap"}`,
			roundTrip: func(b []byte) (map[string]json.RawMessage, []byte, error) {
				return extraRoundTrip[Snapshot](b, func(v Snapshot) map[string]json.RawMessage { return v.Extra })
			},
		},
		{
			name:  "LocalTransfer",
			input: `{"boundJournal":"j1","futureField":[true]}`,
			roundTrip: func(b []byte) (map[string]json.RawMessage, []byte, error) {
				return extraRoundTrip[LocalTransfer](b, func(v LocalTransfer) map[string]json.RawMessage { return v.Extra })
			},
		},
		{
			name:  "State",
			input: `{"schemaVersion":4,"journalId":"j1","revision":"r1","manifest":[],"collections":{},"timeZone":"Europe/Warsaw","session":null,"current":null,"editor":null,"wake":false,"filter":"today","lastBackupAt":null,"entries":[],"futureField":{"v":1}}`,
			roundTrip: func(b []byte) (map[string]json.RawMessage, []byte, error) {
				return extraRoundTrip[State](b, func(v State) map[string]json.RawMessage { return v.Extra })
			},
		},
		{
			name:  "Device",
			input: `{"deviceId":"d1","role":"desktop","futureField":123}`,
			roundTrip: func(b []byte) (map[string]json.RawMessage, []byte, error) {
				return extraRoundTrip[Device](b, func(v Device) map[string]json.RawMessage { return v.Extra })
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			extra, out, err := tc.roundTrip([]byte(tc.input))
			mustNoErr(t, err)
			if _, ok := extra["futureField"]; !ok {
				t.Fatalf("Extra does not contain \"futureField\": %v (input %s)", extra, tc.input)
			}
			if !strings.Contains(string(out), `"futureField"`) {
				t.Fatalf("marshaled output does not contain \"futureField\": %s", out)
			}
		})
	}
}

func TestExtraKnownFieldWinsOnMarshal(t *testing.T) {
	entry := Entry{
		ID:   "x",
		Note: "known",
		Extra: map[string]json.RawMessage{
			"note":        json.RawMessage(`"evil"`),
			"futureField": json.RawMessage(`1`),
		},
	}
	out, err := json.Marshal(entry)
	mustNoErr(t, err)
	if !strings.Contains(string(out), `"note":"known"`) {
		t.Fatalf("expected known note to win, got %s", out)
	}
	if strings.Contains(string(out), "evil") {
		t.Fatalf("Extra note value leaked into output: %s", out)
	}
	if !strings.Contains(string(out), `"futureField"`) {
		t.Fatalf("expected futureField in output, got %s", out)
	}

	state := FreshState(fixedDeps(1))
	state.Extra = map[string]json.RawMessage{
		"schemaVersion": json.RawMessage(`999`),
		"futureField":   json.RawMessage(`true`),
	}
	out, err = json.Marshal(state)
	mustNoErr(t, err)
	var m map[string]any
	mustNoErr(t, json.Unmarshal(out, &m))
	if m["schemaVersion"] != float64(4) {
		t.Fatalf("expected known schemaVersion 4 to win over Extra, got %v (output %s)", m["schemaVersion"], out)
	}
	if _, ok := m["futureField"]; !ok {
		t.Fatalf("expected futureField in output, got %s", out)
	}
}

func TestMarshalNilSlicesBecomeEmptyArrays(t *testing.T) {
	assertContains := func(label string, v any, subs ...string) {
		t.Helper()
		out, err := json.Marshal(v)
		mustNoErr(t, err)
		for _, sub := range subs {
			if !strings.Contains(string(out), sub) {
				t.Errorf("%s: expected %q in %s", label, sub, out)
			}
		}
	}
	assertContains("Assignment", Assignment{ID: "a"}, `"clusterIds":[]`)
	assertContains("Batch", Batch{ID: "b"}, `"sources":[]`, `"decided":[]`)
	assertContains("State", State{}, `"entries":[]`, `"manifest":[]`)
}

func TestEncodeDecodeBackupDigestStable(t *testing.T) {
	source := FreshState(fixedDeps(1000))
	source.Extra = map[string]json.RawMessage{
		"futureStateField": json.RawMessage(`{"v":1}`),
	}
	source.Entries = []Entry{
		testEntry("a", 10, 20, "nowa"),
		testEntry("b", 30, 40, "dodana"),
	}
	source.Session = &Session{Start: 5}
	source.Current = &Running{Start: 9}

	text1 := EncodeBackup(source, 100, []any{})
	if !strings.Contains(text1, `"futureStateField"`) {
		t.Fatalf("expected text1 to contain \"futureStateField\", got %s", text1)
	}
	p1, err := DecodeBackup(text1)
	mustNoErr(t, err)
	if _, ok := p1.Incoming.Extra["futureStateField"]; !ok {
		t.Fatalf("expected p1.Incoming.Extra to contain \"futureStateField\", got %v", p1.Incoming.Extra)
	}

	text2 := EncodeBackup(p1.Incoming, 100, []any{})
	p2, err := DecodeBackup(text2)
	mustNoErr(t, err)
	if p1.Digest != p2.Digest {
		t.Fatalf("digest changed across backup round-trip: p1=%q p2=%q", p1.Digest, p2.Digest)
	}
	if len(p2.Incoming.Entries) != 2 {
		t.Fatalf("expected 2 entries after round-trip, got %d", len(p2.Incoming.Entries))
	}
}
