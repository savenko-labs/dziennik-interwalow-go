package journal

import (
	"encoding/json"
	"testing"
)

func TestJSNumberFormat(t *testing.T) {
	cases := []struct {
		in   float64
		want string
	}{
		{0, "0"},
		{1, "1"},
		{-0.0, "0"},
		{1e20, "100000000000000000000"},
		{1e21, "1e+21"},
		{1e-7, "1e-7"},
		{1.5e-7, "1.5e-7"},
		{123.5, "123.5"},
		{-42, "-42"},
		{1e15 + 0.5, "1000000000000000.5"},
		{1793224800000, "1793224800000"},
	}
	for _, c := range cases {
		if got := jsNumberFormat(c.in); got != c.want {
			t.Errorf("jsNumberFormat(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestJSStringEscape(t *testing.T) {
	got := jsStringEscape("a\"b\\c\bd\fe\nf\rg\t\x01\x1f<>&\u2028\u2029\u0105")
	want := "\"a\\\"b\\\\c\\bd\\fe\\nf\\rg\\t\\u0001\\u001f<>&\u2028\u2029\u0105\""
	if got != want {
		t.Errorf("jsStringEscape = %q, want %q", got, want)
	}
}
func TestCanonicalStringifyKeyOrder(t *testing.T) {
	a := canonicalStringify(map[string]any{"b": 1.0, "a": map[string]any{"d": true, "c": nil}})
	b := canonicalStringify(map[string]any{"a": map[string]any{"c": nil, "d": true}, "b": json.Number("1")})
	want := `{"a":{"c":null,"d":true},"b":1}`
	if a != want || b != want {
		t.Errorf("canonical = %q / %q, want %q", a, b, want)
	}
}

func TestCanonicalStringifyUTF16Sort(t *testing.T) {
	// UTF-16 code unit order: U+10000 = D800 DC00 sorts before U+E000.
	got := canonicalStringify(map[string]any{"\ue000": 1.0, "\U00010000": 2.0})
	want := "{\"\U00010000\":2,\"\ue000\":1}"
	if got != want {
		t.Errorf("canonical = %q, want %q", got, want)
	}
}
func TestJSStringifyLegacyInput(t *testing.T) {
	got := jsStringifyValue([]any{"a", 10.0, 20.0, "n", "", false})
	want := `["a",10,20,"n","",false]`
	if got != want {
		t.Errorf("jsStringifyValue = %q, want %q", got, want)
	}
}

func TestExtraFieldsSurviveRoundTrip(t *testing.T) {
	raw := []byte(`{"id":"x","start":1,"end":2,"note":"n","tag":"","blocked":false,"futureField":{"z":[1,2]},"revisionId":"r1","previousRevisionId":null,"updatedAt":5}`)
	var e Entry
	if err := json.Unmarshal(raw, &e); err != nil {
		t.Fatal(err)
	}
	out := GenericFromEntry(e)
	future, ok := out["futureField"].(map[string]any)
	if !ok {
		t.Fatalf("futureField lost: %v", out)
	}
	if future["z"] == nil {
		t.Fatalf("nested extra lost: %v", future)
	}
}

func TestPLLowerAndCompare(t *testing.T) {
	if got := PLLower("İ"); got != "i̇" {
		t.Errorf("PLLower(İ) = %q", got)
	}
	if PLLower("ABCĄ") != "abcą" {
		t.Errorf("PLLower = %q", PLLower("ABCĄ"))
	}
	if PLCompare("ą", "b") >= 0 {
		t.Error("ą should sort before b")
	}
	if PLCompare("z", "a") <= 0 {
		t.Error("z should sort after a")
	}
	if PLCompare("z", "ź") >= 0 || PLCompare("ź", "ż") >= 0 {
		t.Error("Polish order should be z < ź < ż")
	}
	if PLCompare("ab", "aa") <= 0 {
		t.Error("ab should sort after aa")
	}
	if PLCompare("x", "x") != 0 {
		t.Error("equal strings should compare 0")
	}
	// Case-insensitive primary, raw byte tie-break: "A" < "a".
	if PLCompare("a", "A") <= 0 {
		t.Error("raw tie-break: a should be after A")
	}
}

func TestFormatDuration(t *testing.T) {
	cases := map[float64]string{
		0:        "00:00",
		999:      "00:00",
		59000:    "00:59",
		60000:    "01:00",
		3599000:  "59:59",
		3600000:  "1:00:00",
		3661000:  "1:01:01",
		-5000:    "00:00",
		36000000: "10:00:00",
	}
	for in, want := range cases {
		if got := FormatDuration(in); got != want {
			t.Errorf("FormatDuration(%v) = %q, want %q", in, got, want)
		}
	}
}

func TestFormatLabels(t *testing.T) {
	loc := warsawLoc(t)
	ts := parseMS("2026-03-29T10:00:00+02:00") // Sunday
	if got := FormatDayLabel(ts, loc); got != "niedz., 29 mar 2026" {
		t.Errorf("FormatDayLabel = %q", got)
	}
	ts2 := parseMS("2026-12-05T09:05:03+01:00") // Saturday
	if got := FormatDayLabel(ts2, loc); got != "sob., 5 gru 2026" {
		t.Errorf("FormatDayLabel = %q", got)
	}
	if got := FormatDateTimePL(ts2, loc); got != "05.12.2026, 09:05:03" {
		t.Errorf("FormatDateTimePL = %q", got)
	}
	if got := FormatClock(ts2, loc); got != "09:05" {
		t.Errorf("FormatClock = %q", got)
	}
	if got := FormatDate(ts2, loc); got != "2026-12-05" {
		t.Errorf("FormatDate = %q", got)
	}
	if got := FormatTime(ts2, loc); got != "09:05:03" {
		t.Errorf("FormatTime = %q", got)
	}
	key, err := DayKeyOf(ts2, "Europe/Warsaw")
	mustNoErr(t, err)
	if key != "2026-12-05" {
		t.Errorf("DayKeyOf = %q", key)
	}
	if _, err := DayKeyOf(ts2, "Nope/Zone"); err == nil {
		t.Error("DayKeyOf with bad zone should error")
	}
}

func TestValidTimeBounds(t *testing.T) {
	if !ValidTime(0) || !ValidTime(8640000000000000) {
		t.Error("bounds should be valid")
	}
	if ValidTime(-1) || ValidTime(8640000000000001) {
		t.Error("out of range should be invalid")
	}
}

func TestGroupDaysSplitAndRunning(t *testing.T) {
	loc := warsawLoc(t)
	overnight := Entry{ID: "n", Start: parseMS("2026-12-04T23:00:00+01:00"), End: parseMS("2026-12-05T01:00:00+01:00")}
	now := parseMS("2026-12-05T12:00:00+01:00")
	days := GroupDays([]Entry{overnight}, &Running{Start: parseMS("2026-12-05T11:00:00+01:00")}, now, loc)
	if len(days) != 2 {
		t.Fatalf("want 2 days, got %d (%+v)", len(days), days)
	}
	// Sorted by key desc: Dec 5 first with overnight part 1h + running 1h.
	dec5 := days[0]
	if FormatDate(dec5.Key, loc) != "2026-12-05" {
		t.Fatalf("first day = %s", FormatDate(dec5.Key, loc))
	}
	if dec5.Total != 2*3600000 {
		t.Errorf("dec5 total = %v, want %v", dec5.Total, 2*3600000)
	}
	runningParts := 0
	for _, p := range dec5.Parts {
		if p.Running {
			runningParts++
			if !p.Live {
				t.Error("last running part should be live")
			}
		}
	}
	if runningParts != 1 {
		t.Errorf("want 1 running part, got %d", runningParts)
	}
	if days[1].Total != 3600000 {
		t.Errorf("dec4 total = %v, want 3600000", days[1].Total)
	}
}
