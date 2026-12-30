// Package edit applies the changes people make to a converted build before it is saved.
// The page only sees plain text; parts that weren't changed keep their exact original form.
package edit

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/aharrisaz/exile_builder/internal/convert"
	"github.com/aharrisaz/exile_builder/internal/planner"
)

type Stage struct {
	Name     string   `json:"name"`
	Passives []string `json:"passives"` // notes, one for each passive
	Skills   []Skill  `json:"skills"`
	Gear     []Gear   `json:"gear"`
}

type Skill struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Supports []Gem  `json:"supports"`
}

type Gem struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type Gear struct {
	ID   string `json:"id"`
	X    int    `json:"x"`
	Text string `json:"text"`
	// Pick is "unique" or "base" when the item was picked from the list, which
	// gives it a new title instead of the look of the item it replaces.
	Pick string `json:"pick,omitempty"`
}

// The planner's own field names.
type filePassive struct {
	ID        string `json:"id"`
	WeaponSet *int   `json:"weapon_set,omitempty"`
	Text      string `json:"additional_text,omitempty"`
}
type fileGem struct {
	ID       string            `json:"id"`
	Text     string            `json:"additional_text,omitempty"`
	Supports []json.RawMessage `json:"support_skills,omitempty"`
}
type fileSlot struct {
	ID   string `json:"inventory_id"`
	X    int    `json:"slot_x"`
	Text string `json:"additional_text,omitempty"`
}

// supports can be a bare id or an object.
func readGem(raw json.RawMessage) (g fileGem, err error) {
	if json.Unmarshal(raw, &g.ID) == nil {
		return g, nil
	}
	return g, json.Unmarshal(raw, &g)
}

// View is a converted stage as the page edits it.
func View(s convert.Stage) (Stage, error) {
	v := Stage{Name: s.Name, Passives: []string{}, Skills: []Skill{}, Gear: []Gear{}}
	for _, raw := range s.Build.Passives {
		var p filePassive
		if err := json.Unmarshal(raw, &p); err != nil {
			return v, err
		}
		v.Passives = append(v.Passives, p.Text)
	}
	for _, raw := range s.Build.Skills {
		g, err := readGem(raw)
		if err != nil {
			return v, err
		}
		k := Skill{ID: g.ID, Text: g.Text, Supports: []Gem{}}
		for _, r := range g.Supports {
			sup, err := readGem(r)
			if err != nil {
				return v, err
			}
			k.Supports = append(k.Supports, Gem{sup.ID, sup.Text})
		}
		v.Skills = append(v.Skills, k)
	}
	for _, raw := range s.Build.Slots {
		var g fileSlot
		if err := json.Unmarshal(raw, &g); err != nil {
			return v, err
		}
		v.Gear = append(v.Gear, Gear{ID: g.ID, X: g.X, Text: plain(g.Text)})
	}
	return v, nil
}

const maxText = 5000

// Apply returns the original stage's build with the page's version of it.
func Apply(original convert.Stage, c convert.Catalog, want Stage) (b planner.Build, changed bool, err error) {
	b = original.Build
	was, err := View(original)
	if err != nil {
		return b, false, err
	}
	if len(want.Passives) != len(b.Passives) {
		return b, false, fmt.Errorf("the passive notes of %q don't match its passives", want.Name)
	}
	support := map[string]bool{}
	for _, g := range c.Gems {
		support[g.ID] = g.Support
	}
	for _, k := range was.Skills { // whatever the build came with is fine
		support[k.ID] = false
		for _, s := range k.Supports {
			support[s.ID] = true
		}
	}
	slots := map[string]bool{}
	for _, s := range c.Slots {
		slots[slotKey(s.ID, s.X)] = true
	}
	oldGear := map[string]string{}
	for i, g := range was.Gear {
		slots[slotKey(g.ID, g.X)] = true
		var raw fileSlot
		json.Unmarshal(b.Slots[i], &raw)
		oldGear[slotKey(g.ID, g.X)] = raw.Text
	}

	passives := make([]json.RawMessage, len(b.Passives))
	for i, raw := range b.Passives {
		passives[i] = raw
		if text := tidy(want.Passives[i]); text != was.Passives[i] {
			var p filePassive
			if err := json.Unmarshal(raw, &p); err != nil {
				return b, false, err
			}
			p.Text = text
			passives[i], changed = encode(p), true
		}
		if err := checkLength(want.Passives[i]); err != nil {
			return b, false, err
		}
	}

	if len(want.Skills) != len(was.Skills) || len(want.Gear) != len(was.Gear) {
		changed = true
	}
	skills := []json.RawMessage{}
	for i, k := range want.Skills {
		if i < len(was.Skills) && same(k, was.Skills[i]) {
			skills = append(skills, b.Skills[i])
			continue
		}
		changed = true
		if isSupport, ok := support[k.ID]; !ok || isSupport {
			return b, false, fmt.Errorf("%q isn't a skill gem", k.ID)
		}
		if err := checkLength(k.Text); err != nil {
			return b, false, err
		}
		g := fileGem{ID: k.ID, Text: tidy(k.Text)}
		for _, s := range k.Supports {
			if !support[s.ID] {
				return b, false, fmt.Errorf("%q isn't a support gem", s.ID)
			}
			if err := checkLength(s.Text); err != nil {
				return b, false, err
			}
			if text := tidy(s.Text); text != "" {
				g.Supports = append(g.Supports, encode(fileGem{ID: s.ID, Text: text}))
			} else {
				g.Supports = append(g.Supports, encode(s.ID))
			}
		}
		skills = append(skills, encode(g))
	}

	gear, used := []json.RawMessage{}, map[string]bool{}
	for i, g := range want.Gear {
		key := slotKey(g.ID, g.X)
		if !slots[key] {
			return b, false, fmt.Errorf("the planner has no gear slot %q", key)
		}
		if used[key] {
			return b, false, fmt.Errorf("the gear slot %q is used twice", key)
		}
		used[key] = true
		if err := checkLength(g.Text); err != nil {
			return b, false, err
		}
		if i < len(was.Gear) && g == was.Gear[i] {
			gear = append(gear, b.Slots[i])
			continue
		}
		changed = true
		text := ""
		switch g.Pick {
		case "unique":
			text = title(tidy(g.Text), 2, "<unique>")
		case "base":
			text = title(tidy(g.Text), 1, "")
		default:
			text = restyle(oldGear[key], tidy(g.Text))
		}
		gear = append(gear, encode(fileSlot{g.ID, g.X, text}))
	}
	b.Passives, b.Skills, b.Slots = passives, skills, gear
	return b, changed, nil
}

func slotKey(id string, x int) string { return fmt.Sprintf("%s:%d", id, x) }

func same(a, b Skill) bool {
	if a.ID != b.ID || a.Text != b.Text || len(a.Supports) != len(b.Supports) {
		return false
	}
	for i := range a.Supports {
		if a.Supports[i] != b.Supports[i] {
			return false
		}
	}
	return true
}

func checkLength(s string) error {
	if utf8.RuneCountInString(s) > maxText {
		return fmt.Errorf("a note is too long (more than %d characters)", maxText)
	}
	return nil
}

func encode(v any) json.RawMessage {
	b, _ := json.Marshal(v) // only strings and numbers, so it can't fail
	return b
}

// tidy drops braces, which would break the planner's text styles.
func tidy(s string) string {
	s = strings.NewReplacer("\r\n", "\n", "{", "", "}", "").Replace(s)
	return strings.TrimRight(s, " \t\n")
}
