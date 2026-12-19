package journal

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// --- JS-exact JSON helpers -------------------------------------------------

// jsNumberFormat formats f the way JS JSON.stringify formats a Number:
// shortest round-trip decimal, integers below 1e21 in plain notation,
// exponential notation with a signed exponent without leading zeros
// otherwise ("1e+21", "1e-7"). Negative zero is "0". Non-finite values
// (unreachable from JSON.parse except overflow such as 1e999) become "null",
// matching JSON.stringify(Infinity/NaN).
func jsNumberFormat(f float64) string {
	if f == 0 {
		return "0"
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return "null"
	}
	abs := math.Abs(f)
	if abs >= 1e-6 && abs < 1e21 {
		// JS uses plain decimal notation in this range regardless of the
		// number of significant digits.
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	if i := strings.IndexByte(s, 'e'); i >= 0 {
		mantissa, exp := s[:i], s[i+1:]
		sign := ""
		if strings.HasPrefix(exp, "+") {
			sign = "+"
			exp = exp[1:]
		} else if strings.HasPrefix(exp, "-") {
			sign = "-"
			exp = exp[1:]
		}
		exp = strings.TrimLeft(exp, "0")
		if exp == "" {
			exp = "0"
		}
		s = mantissa + "e" + sign + exp
	}
	return s
}

// jsStringEscape escapes s exactly like JS JSON.stringify for a string:
// ", \, \b \f \n \r \t, other control chars < 0x20 as \u00xx (lowercase).
// All other runes (including <>& and U+2028/U+2029) are left raw.
func jsStringEscape(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

func jsStringifyScalar(v any) (string, bool) {
	switch t := v.(type) {
	case nil:
		return "null", true
	case bool:
		if t {
			return "true", true
		}
		return "false", true
	case string:
		return jsStringEscape(t), true
	case json.Number:
		f, err := t.Float64()
		if err != nil && !isRangeErr(err) {
			return "null", true
		}
		return jsNumberFormat(f), true
	case float64:
		return jsNumberFormat(t), true
	case float32:
		return jsNumberFormat(float64(t)), true
	case int:
		return strconv.FormatInt(int64(t), 10), true
	case int64:
		return strconv.FormatInt(t, 10), true
	case int32:
		return strconv.FormatInt(int64(t), 10), true
	case uint:
		return strconv.FormatUint(uint64(t), 10), true
	case uint64:
		return strconv.FormatUint(t, 10), true
	case uint32:
		return strconv.FormatUint(uint64(t), 10), true
	}
	return "", false
}

func isRangeErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "value out of range")
}

// jsStringifyValue is JSON.stringify for the small value shapes used by the
// legacy streams (arrays of strings/numbers/bools). Maps fall back to
// canonicalStringify (keys sorted) because Go maps have no insertion order.
func jsStringifyValue(v any) string {
	if s, ok := jsStringifyScalar(v); ok {
		return s
	}
	switch t := v.(type) {
	case []any:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = jsStringifyValue(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case []string:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = jsStringifyValue(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		return canonicalStringify(t)
	}
	// Typed slices/structs: round-trip through generic JSON.
	if g, err := toGenericValue(v); err == nil {
		return canonicalStringify(g)
	}
	return "null"
}

// utf16Units returns the UTF-16 code units of s.
// Limitation: a JS string can hold lone surrogates (JSON.parse("\ud800")
// keeps one), but a Go string cannot. The JSON decoder replaces invalid
// UTF-8 / lone-surrogate escapes with U+FFFD, so canonical ordering and
// content can differ from JS in that pathological case. Accepted.
func utf16Units(s string) []uint16 {
	return utf16.Encode([]rune(s))
}

func utf16Len(s string) int { return len(utf16Units(s)) }

// compareUTF16 compares two strings by UTF-16 code unit order — the JS
// default string sort order (Object.keys(...).sort()).
func compareUTF16(a, b string) int {
	ua, ub := utf16Units(a), utf16Units(b)
	for i := 0; i < len(ua) && i < len(ub); i++ {
		if ua[i] != ub[i] {
			if ua[i] < ub[i] {
				return -1
			}
			return 1
		}
	}
	switch {
	case len(ua) < len(ub):
		return -1
	case len(ua) > len(ub):
		return 1
	}
	return 0
}

// canonicalStringify is the exchange.js canonical(): recursive object
// serialization with keys sorted by JS default string sort (UTF-16 code
// units), arrays preserved, strings JS-escaped, numbers JS-formatted.
// json.Number is parsed to float64 first (losing >2^53 precision like JS).
func canonicalStringify(v any) string {
	if s, ok := jsStringifyScalar(v); ok {
		return s
	}
	switch t := v.(type) {
	case []any:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = canonicalStringify(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case []string:
		parts := make([]string, len(t))
		for i, e := range t {
			parts[i] = canonicalStringify(e)
		}
		return "[" + strings.Join(parts, ",") + "]"
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool { return compareUTF16(keys[i], keys[j]) < 0 })
		parts := make([]string, len(keys))
		for i, k := range keys {
			parts[i] = jsStringEscape(k) + ":" + canonicalStringify(t[k])
		}
		return "{" + strings.Join(parts, ",") + "}"
	}
	if g, err := toGenericValue(v); err == nil {
		return canonicalStringify(g)
	}
	return "null"
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// --- generic JSON decode helpers -------------------------------------------

// decodeJSONAny decodes JSON with UseNumber into any
// (map[string]any / []any / string / bool / nil / json.Number) and rejects
// trailing non-whitespace, like JSON.parse.
func decodeJSONAny(text string) (any, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("unexpected trailing JSON data")
		}
		return nil, err
	}
	return v, nil
}

// DecodeJSONAny is decodeJSONAny exported for the UI shell.
func DecodeJSONAny(text string) (any, error) { return decodeJSONAny(text) }

// decodeJSONObject decodes text and requires a JSON object.
func decodeJSONObject(text string) (map[string]any, error) {
	v, err := decodeJSONAny(text)
	if err != nil {
		return nil, err
	}
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("top-level JSON value is not an object")
	}
	return m, nil
}

func toGenericValue(v any) (any, error) {
	b, err := marshalNoEscape(v)
	if err != nil {
		return nil, err
	}
	return decodeJSONAny(string(b))
}

// marshalNoEscape marshals compact JSON without HTML escaping and without a
// trailing newline (what JS JSON.stringify produces).
func marshalNoEscape(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimSuffix(buf.Bytes(), []byte("\n")), nil
}

func marshalStringNoEscape(v any) string {
	b, err := marshalNoEscape(v)
	if err != nil {
		return "null"
	}
	return string(b)
}

// marshalPrettyNoEscape marshals with two-space indent, no HTML escaping and
// no trailing newline, like JSON.stringify(v, null, 2).
func marshalPrettyNoEscape(v any) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return "null"
	}
	return string(bytes.TrimSuffix(buf.Bytes(), []byte("\n")))
}

// --- generic value accessors ------------------------------------------------

func asMap(v any) (map[string]any, bool) {
	m, ok := v.(map[string]any)
	return m, ok
}

func asSlice(v any) ([]any, bool) {
	s, ok := v.([]any)
	return s, ok
}

func numVal(v any) (float64, bool) {
	switch t := v.(type) {
	case json.Number:
		f, err := t.Float64()
		if err != nil && !isRangeErr(err) {
			return 0, false
		}
		return f, true
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case int32:
		return float64(t), true
	case uint64:
		return float64(t), true
	case uint32:
		return float64(t), true
	case uint:
		return float64(t), true
	}
	return 0, false
}

func strVal(v any) (string, bool) {
	s, ok := v.(string)
	return s, ok
}

func boolVal(v any) (bool, bool) {
	b, ok := v.(bool)
	return b, ok
}

// safeIntVal reports whether v is a JS safe integer (|n| <= 2^53-1).
func safeIntVal(v any) (int64, bool) {
	f, ok := numVal(v)
	if !ok || f != math.Trunc(f) || math.Abs(f) > 9007199254740991 {
		return 0, false
	}
	return int64(f), true
}

func isIntegralNum(v any) bool {
	f, ok := numVal(v)
	return ok && f == math.Trunc(f)
}

// isTruthyJSON mirrors JS truthiness for JSON-parsed values: null/false/0/""
// are falsy; objects and arrays are truthy even when empty.
func isTruthyJSON(v any) bool {
	switch t := v.(type) {
	case nil:
		return false
	case bool:
		return t
	case string:
		return t != ""
	}
	if f, ok := numVal(v); ok {
		return f != 0
	}
	return true
}

func genericEqual(a, b any) bool {
	return canonicalStringify(a) == canonicalStringify(b)
}
