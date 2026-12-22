package journal

import (
	"encoding/json"
	"math"
	"unicode/utf8"
)

// Per-entry AI enrichment: an optional `ai` object an external AI fills in
// an exported backup file. Values are ascii codes; Polish labels live in
// the UI. Unknown subfields survive round-trips via Extra, like every other
// typed row in this package.

var WorthValues = []string{"routine", "development", "important", "recovery", "relations", "enjoyment", "distraction"}

var TagValues = []string{"sport", "social", "sedentary"}

var AchievementKinds = []string{"milestone", "closure", "discovery", "increment", "failed_attempt"}

func WorthKnown(w string) bool {
	for _, v := range WorthValues {
		if v == w {
			return true
		}
	}
	return false
}

func TagKnown(t string) bool {
	for _, v := range TagValues {
		if v == t {
			return true
		}
	}
	return false
}

func AchievementKindKnown(k string) bool {
	for _, v := range AchievementKinds {
		if v == k {
			return true
		}
	}
	return false
}

// AIPart is one part of a mixed entry. Minutes nil means the split between
// parts is unknown; no allocation may be invented for the remainder.
type AIPart struct {
	Title   string                     `json:"title,omitempty"`
	Minutes *float64                   `json:"minutes"`
	Worth   *string                    `json:"worth"`
	Extra   map[string]json.RawMessage `json:"-"`
}

var aiPartKnown = knownKeys("title", "minutes", "worth")

func (p AIPart) MarshalJSON() ([]byte, error) {
	type Alias AIPart
	return marshalWithExtra((*Alias)(&p), p.Extra)
}

func (p *AIPart) UnmarshalJSON(data []byte) error {
	type Alias AIPart
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*p = AIPart(a)
	p.Extra = extractExtra(data, aiPartKnown)
	return nil
}

// AIPoints are 0..4 scores; nil means unknown (e.g. sleep), never zero.
type AIPoints struct {
	Intensity *int                       `json:"intensity"`
	Novelty   *int                       `json:"novelty"`
	Progress  *int                       `json:"progress"`
	Extra     map[string]json.RawMessage `json:"-"`
}

var aiPointsKnown = knownKeys("intensity", "novelty", "progress")

func (p AIPoints) MarshalJSON() ([]byte, error) {
	type Alias AIPoints
	return marshalWithExtra((*Alias)(&p), p.Extra)
}

func (p *AIPoints) UnmarshalJSON(data []byte) error {
	type Alias AIPoints
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*p = AIPoints(a)
	p.Extra = extractExtra(data, aiPointsKnown)
	return nil
}

type AIAchievement struct {
	Text  string                     `json:"text,omitempty"`
	Kind  string                     `json:"kind,omitempty"`
	Stars int                        `json:"stars,omitempty"`
	Extra map[string]json.RawMessage `json:"-"`
}

var aiAchievementKnown = knownKeys("text", "kind", "stars")

func (a AIAchievement) MarshalJSON() ([]byte, error) {
	type Alias AIAchievement
	return marshalWithExtra((*Alias)(&a), a.Extra)
}

func (a *AIAchievement) UnmarshalJSON(data []byte) error {
	type Alias AIAchievement
	var v Alias
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*a = AIAchievement(v)
	a.Extra = extractExtra(data, aiAchievementKnown)
	return nil
}

// EntryAI is the optional per-entry enrichment block.
type EntryAI struct {
	Title       string                     `json:"title,omitempty"`
	Worth       *string                    `json:"worth"`
	Tags        []string                   `json:"tags,omitempty"`
	Mixed       bool                       `json:"mixed,omitempty"`
	Parts       []AIPart                   `json:"parts,omitempty"`
	Points      *AIPoints                  `json:"points,omitempty"`
	Achievement *AIAchievement             `json:"achievement,omitempty"`
	Extra       map[string]json.RawMessage `json:"-"`
}

var entryAIKnown = knownKeys("title", "worth", "tags", "mixed", "parts", "points", "achievement")

func (ai EntryAI) MarshalJSON() ([]byte, error) {
	type Alias EntryAI
	return marshalWithExtra((*Alias)(&ai), ai.Extra)
}

func (ai *EntryAI) UnmarshalJSON(data []byte) error {
	type Alias EntryAI
	var a Alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*ai = EntryAI(a)
	ai.Extra = extractExtra(data, entryAIKnown)
	return nil
}

func cloneStrPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneFloatPtr(p *float64) *float64 {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func cloneIntPtr(p *int) *int {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

// CloneEntryAI deep-copies an enrichment block (nil stays nil).
func CloneEntryAI(ai *EntryAI) *EntryAI {
	if ai == nil {
		return nil
	}
	out := &EntryAI{
		Title: ai.Title,
		Worth: cloneStrPtr(ai.Worth),
		Mixed: ai.Mixed,
		Extra: copyExtra(ai.Extra),
	}
	if ai.Tags != nil {
		out.Tags = append([]string{}, ai.Tags...)
	}
	if ai.Parts != nil {
		out.Parts = make([]AIPart, len(ai.Parts))
		for i, p := range ai.Parts {
			out.Parts[i] = AIPart{
				Title:   p.Title,
				Minutes: cloneFloatPtr(p.Minutes),
				Worth:   cloneStrPtr(p.Worth),
				Extra:   copyExtra(p.Extra),
			}
		}
	}
	if ai.Points != nil {
		out.Points = &AIPoints{
			Intensity: cloneIntPtr(ai.Points.Intensity),
			Novelty:   cloneIntPtr(ai.Points.Novelty),
			Progress:  cloneIntPtr(ai.Points.Progress),
			Extra:     copyExtra(ai.Points.Extra),
		}
	}
	if ai.Achievement != nil {
		out.Achievement = &AIAchievement{
			Text:  ai.Achievement.Text,
			Kind:  ai.Achievement.Kind,
			Stars: ai.Achievement.Stars,
			Extra: copyExtra(ai.Achievement.Extra),
		}
	}
	return out
}

// IsEmptyEntryAI reports whether the block carries no information (the
// export template): applying it must never erase a real local block.
func IsEmptyEntryAI(ai *EntryAI) bool {
	if ai == nil {
		return true
	}
	if ai.Title != "" || ai.Worth != nil || len(ai.Tags) > 0 || ai.Mixed || len(ai.Parts) > 0 || ai.Achievement != nil {
		return false
	}
	if ai.Points != nil && (ai.Points.Intensity != nil || ai.Points.Novelty != nil || ai.Points.Progress != nil) {
		return false
	}
	return true
}

// ValidateEntryAI returns "" when the block is usable, else a short Polish
// reason. Invalid blocks are skipped at import, never applied.
func ValidateEntryAI(ai *EntryAI) string {
	if ai == nil {
		return ""
	}
	if utf8.RuneCountInString(ai.Title) > 200 {
		return "za długa nazwa ai"
	}
	if ai.Worth != nil && !WorthKnown(*ai.Worth) {
		return "nieznana wartość worth"
	}
	if len(ai.Tags) > len(TagValues) {
		return "za dużo tagów ai"
	}
	seenTags := map[string]bool{}
	for _, t := range ai.Tags {
		if !TagKnown(t) {
			return "nieznany tag ai"
		}
		if seenTags[t] {
			return "zduplikowany tag ai"
		}
		seenTags[t] = true
	}
	if len(ai.Parts) > 24 {
		return "za dużo części ai"
	}
	for _, p := range ai.Parts {
		if utf8.RuneCountInString(p.Title) > 200 {
			return "za długa nazwa części ai"
		}
		if p.Worth != nil && !WorthKnown(*p.Worth) {
			return "nieznana wartość worth części"
		}
		if p.Minutes != nil && (*p.Minutes < 0 || math.IsNaN(*p.Minutes) || math.IsInf(*p.Minutes, 0)) {
			return "ujemne minuty części ai"
		}
	}
	if ai.Points != nil {
		for _, v := range []*int{ai.Points.Intensity, ai.Points.Novelty, ai.Points.Progress} {
			if v != nil && (*v < 0 || *v > 4) {
				return "punkty ai poza zakresem 0-4"
			}
		}
	}
	if ai.Achievement != nil {
		a := ai.Achievement
		if !AchievementKindKnown(a.Kind) {
			return "nieznany rodzaj osiągnięcia ai"
		}
		if a.Stars < 1 || a.Stars > 4 {
			return "gwiazdki osiągnięcia ai poza zakresem 1-4"
		}
		if a.Text == "" || utf8.RuneCountInString(a.Text) > 500 {
			return "tekst osiągnięcia ai nieprawidłowy"
		}
	}
	return ""
}

// AITitle returns the AI display title, or "" when absent.
func AITitle(e Entry) string {
	if e.AI == nil {
		return ""
	}
	return e.AI.Title
}

// AIWorth returns the entry's main worth code, or "" when unknown.
func AIWorth(e Entry) string {
	if e.AI == nil || e.AI.Worth == nil {
		return ""
	}
	return *e.AI.Worth
}

// AITemplateObj is the empty `ai` template every exported entry carries so
// an external AI sees the shape without an extra prompt.
func AITemplateObj() map[string]any {
	return map[string]any{
		"title":       "",
		"worth":       nil,
		"tags":        []any{},
		"mixed":       false,
		"parts":       []any{},
		"points":      map[string]any{"intensity": nil, "novelty": nil, "progress": nil},
		"achievement": nil,
	}
}

// AIGuideObj is the compact root-level hint in exported files describing
// the `ai` keys and allowed values for an external AI filling the file.
func AIGuideObj() map[string]any {
	return map[string]any{
		"field":       "entries[].ai",
		"title":       "krotka czysta nazwa wyswietlana; nigdy nie zmieniaj oryginalnej notatki (note)",
		"worth":       append([]any{}, "routine|development|important|recovery|relations|enjoyment|distraction lub null=nieznane"),
		"tags":        []any{"sport", "social", "sedentary (mozna kilka; sport/social moga sie laczyc z innymi worth)"},
		"mixed":       "true tylko gdy wpis laczy rozne rodzaje czasu; wtedy parts: [{title, minutes (liczba minut lub null gdy podzial nieznany), worth}]",
		"points":      "{intensity, novelty, progress} kazdy calkowite 0-4 lub null; null dla snu/nieznanego, nigdy 0 za brak danych",
		"achievement": "null albo {text, kind: milestone|closure|discovery|increment|failed_attempt, stars: 1-4}",
		"rules":       "wypelniaj tylko obiekt ai; pola note/start/end/tag/blocked zostaw bez zmian; nieznane worth zostaw null; dla mieszanych bez znanego podzialu minutes zostaw null",
	}
}

// EnsureAITemplateObj injects the empty ai template into a generic entry
// object that has none. Real data is untouched.
func ensureAITemplate(generic map[string]any) {
	if generic == nil {
		return
	}
	if _, ok := generic["ai"]; !ok {
		generic["ai"] = AITemplateObj()
	}
}
