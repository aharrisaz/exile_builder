package edit

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/aharrisaz/exile_builder/internal/convert"
	"github.com/aharrisaz/exile_builder/internal/planner"
)

const helm = "<rgb(255, 255, 119)>{<b>{Dread Crown\nIron Helm}}\n\n<rgb(136, 136, 255)>{+50 to maximum Life}\n<rgb(136, 136, 255)>{+20% to Fire Resistance}"

func raws(s ...string) (out []json.RawMessage) {
	for _, r := range s {
		out = append(out, json.RawMessage(r))
	}
	return
}

func sample() (convert.Stage, convert.Catalog) {
	slot, _ := json.Marshal(map[string]any{"inventory_id": "Helm1", "slot_x": 0, "additional_text": helm, "extra": 1})
	return convert.Stage{Name: "Act 1", Build: planner.Build{
			Passives: raws(`{"id":"p1","weapon_set":0,"additional_text":"Class start."}`, `{"id":"p2","weapon_set":2,"additional_text":"Point 1."}`),
			Skills:   raws(`{"id":"Spark","additional_text":"Level 3","support_skills":["Pierce",{"id":"Haste","additional_text":"Level 2"}]}`),
			Slots:    []json.RawMessage{slot},
		}}, convert.Catalog{
			Gems:  []convert.Gem{{ID: "Comet"}, {ID: "Spark"}, {ID: "Pierce", Support: true}},
			Slots: []convert.Slot{{ID: "Helm1"}, {ID: "Flask1", X: 1}},
		}
}

func view(t *testing.T, s convert.Stage) Stage {
	t.Helper()
	v, err := View(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestUntouchedStaysExactlyTheSame(t *testing.T) {
	s, c := sample()
	b, changed, err := Apply(s, c, view(t, s))
	if err != nil || changed || !reflect.DeepEqual(b, s.Build) {
		t.Errorf("changed %v, err %v\n%s\nwant\n%s", changed, err, b, s.Build)
	}
}

func TestEdits(t *testing.T) {
	s, c := sample()
	v := view(t, s)
	if v.Gear[0].Text != "Dread Crown\nIron Helm\n\n+50 to maximum Life\n+20% to Fire Resistance" {
		t.Fatalf("plain text: %q", v.Gear[0].Text)
	}
	v.Passives[1] = "Take {this} first"
	v.Skills[0].Supports = []Gem{{ID: "Haste", Text: "Level 2"}, {ID: "Pierce", Text: "Later"}}
	v.Skills = append(v.Skills, Skill{ID: "Comet"})
	v.Gear[0].Text = "Dread Crown\nIron Helm\n\n+60 to maximum Life\n+20% to Fire Resistance"
	v.Gear = append(v.Gear, Gear{ID: "Flask1", X: 1, Text: "Lavianga\nMana Flask\n\nFast", Pick: "unique"})
	b, changed, err := Apply(s, c, v)
	if err != nil || !changed {
		t.Fatal(changed, err)
	}
	if string(b.Passives[0]) != string(s.Build.Passives[0]) || string(b.Passives[1]) != `{"id":"p2","weapon_set":2,"additional_text":"Take this first"}` {
		t.Errorf("passives: %s", b.Passives)
	}
	if string(b.Skills[0]) != `{"id":"Spark","additional_text":"Level 3","support_skills":[{"id":"Haste","additional_text":"Level 2"},{"id":"Pierce","additional_text":"Later"}]}` || string(b.Skills[1]) != `{"id":"Comet"}` {
		t.Errorf("skills: %s", b.Skills)
	}
	var g fileSlot
	json.Unmarshal(b.Slots[0], &g)
	if want := "<rgb(255, 255, 119)>{<b>{Dread Crown}}\n<rgb(255, 255, 119)>{<b>{Iron Helm}}\n\n<rgb(136, 136, 255)>{+60 to maximum Life}\n<rgb(136, 136, 255)>{+20% to Fire Resistance}"; g.Text != want {
		t.Errorf("gear:\n%s\nwant\n%s", g.Text, want)
	}
	json.Unmarshal(b.Slots[1], &g)
	if g.X != 1 || g.Text != "<unique>{<b>{Lavianga}}\n<unique>{<b>{Mana Flask}}\n\nFast" {
		t.Errorf("picked unique: %+v", g)
	}
	// The original must stay as it was, because other stages can be copies of it.
	if fresh, _ := sample(); !reflect.DeepEqual(s, fresh) {
		t.Error("the original was changed")
	}
}

func TestRestyleKeepsStylesWhenLinesMove(t *testing.T) {
	got := restyle(helm, "Dread Crown\n+20% to Fire Resistance\nany boots")
	if got != "<rgb(255, 255, 119)>{<b>{Dread Crown}}\n<rgb(136, 136, 255)>{+20% to Fire Resistance}\nany boots" {
		t.Error(got)
	}
	if got := plain("a {b} <c> <red>{d}"); got != "a {b} <c> d" && got != "a {b <c> d" {
		t.Error(got)
	}
}

func TestBadEditsAreRefused(t *testing.T) {
	for name, change := range map[string]func(*Stage){
		"unknown gem":      func(v *Stage) { v.Skills[0].ID = "Nope" },
		"support as skill": func(v *Stage) { v.Skills[0].ID = "Pierce" },
		"skill as support": func(v *Stage) { v.Skills[0].Supports[0].ID = "Comet" },
		"unknown slot":     func(v *Stage) { v.Gear[0].ID = "Hat" },
		"slot twice":       func(v *Stage) { v.Gear = append(v.Gear, v.Gear[0]) },
		"missing passives": func(v *Stage) { v.Passives = nil },
		"long note":        func(v *Stage) { v.Passives[0] = strings.Repeat("x", maxText+1) },
	} {
		s, c := sample()
		v := view(t, s)
		change(&v)
		if _, _, err := Apply(s, c, v); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}
