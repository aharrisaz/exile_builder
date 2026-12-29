package convert

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/aharrisaz/exile_builder/internal/builtin"
	"github.com/aharrisaz/exile_builder/internal/luahost"
	"github.com/aharrisaz/exile_builder/internal/pack"
)

var engineDir string

func TestMain(m *testing.M) {
	ChildMain()
	if len(os.Args) == 6 && os.Args[1] == "oracle" {
		if err := luahost.Run(os.Args[2], os.Args[3], map[string]string{"IN_XML": os.Args[4], "OUT_JSON": os.Args[5]}); err != nil {
			os.Stderr.WriteString(err.Error())
			os.Exit(1)
		}
		os.Exit(0)
	}
	root, err := os.MkdirTemp("", "exile-engine-")
	if err != nil {
		panic(err)
	}
	if engineDir, _, err = (&pack.Store{Root: root, BuiltIn: builtin.Engine}).Current(); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(root)
	os.Exit(code)
}

type passive struct {
	ID        string `json:"id"`
	WeaponSet int    `json:"weapon_set"`
	Text      string `json:"additional_text"`
}
type skill struct {
	ID       string            `json:"id"`
	Supports []json.RawMessage `json:"support_skills"`
	Text     string            `json:"additional_text"`
}
type slot struct {
	ID   string `json:"inventory_id"`
	X    int    `json:"slot_x"`
	Text string `json:"additional_text"`
}
type file struct {
	Ascendancy string              `json:"ascendancy"`
	Passives   []passive           `json:"passives"`
	Skills     []skill             `json:"skills"`
	Slots      []slot              `json:"inventory_slots"`
	Links      map[string][]string `json:"links"` // from the oracle
}

func reshape(t *testing.T, v any) (f file) {
	t.Helper()
	b, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(b, &f)
	}
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func (s skill) key() string {
	var ids []string
	for _, r := range s.Supports {
		var id string
		if json.Unmarshal(r, &id) != nil {
			var o skill
			json.Unmarshal(r, &o)
			id = o.ID
		}
		ids = append(ids, id)
	}
	return s.ID + " + " + strings.Join(ids, ",")
}

func passiveIDs(f file) []string {
	var out []string
	for _, p := range f.Passives {
		if !strings.HasSuffix(strings.TrimRight(p.ID, "_"), "Start") {
			out = append(out, p.ID+"/"+string(rune('0'+p.WeaponSet)))
		}
	}
	sort.Strings(out)
	return out
}

// checkOrder makes sure each passive touches one listed before it.
func checkOrder(t *testing.T, stage string, list []passive, links map[string][]string) {
	t.Helper()
	taken := map[string]bool{}
	for i, p := range list {
		ok := i == 0 || strings.Contains(p.Text, "Not connected")
		for _, other := range links[p.ID] {
			ok = ok || taken[other] || strings.HasPrefix(other, "Ascendancy") && strings.HasSuffix(strings.TrimRight(other, "_"), "Start")
		}
		if !ok {
			t.Errorf("%s: passive %d (%s) can't be reached yet", stage, i, p.ID)
		}
		if strings.Contains(p.Text, "Pick") && strings.Contains(p.Text, "Allocate") {
			t.Errorf("%s: attribute named twice: %s", stage, p.Text)
		}
		taken[p.ID] = true
	}
}

func local(t *testing.T, name string) (string, []byte) {
	t.Helper()
	p, _ := filepath.Abs(filepath.Join("..", "..", "testdata", "local", name))
	b, err := os.ReadFile(p)
	if err != nil {
		t.Skip("needs the local sample ", name)
	}
	return p, b
}

func TestMatchesPathOfBuilding(t *testing.T) {
	for _, name := range []string{"../sample.xml", "smith96.xml", "old_tree.xml", "six_stages.xml", "shared_sets.xml"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path, xml := local(t, name)
			oracleLua, _ := filepath.Abs("../../testdata/oracle.lua")
			out := filepath.Join(t.TempDir(), "oracle.json")
			exe, _ := os.Executable()
			oracleErr := make(chan error, 1)
			go func() {
				b, err := exec.Command(exe, "oracle", engineDir, oracleLua, path, out).CombinedOutput()
				if err != nil {
					t.Logf("%s", b)
				}
				oracleErr <- err
			}()
			res, err := Run(context.Background(), engineDir, xml)
			if oerr := <-oracleErr; oerr != nil {
				t.Fatal(oerr)
			}
			if err != nil {
				t.Fatal(err)
			}
			b, _ := os.ReadFile(out)
			var oracle []file
			if err := json.Unmarshal(b, &oracle); err != nil {
				t.Fatal(err)
			}
			if len(res.Stages) != len(oracle) {
				t.Fatalf("%d stages, Path of Building has %d", len(res.Stages), len(oracle))
			}
			for i, s := range res.Stages {
				got, want := reshape(t, s.Build), oracle[i]
				t.Logf("%s: %d passives, %d skills, %d slots, left out %q, notes %q", s.Name, len(got.Passives), len(got.Skills), len(got.Slots), s.LeftOut, s.Notes)
				if got.Ascendancy != want.Ascendancy {
					t.Errorf("%s: ascendancy %q, want %q", s.Name, got.Ascendancy, want.Ascendancy)
				}
				if s.Points+s.AscendancyPoints == 0 {
					t.Errorf("%s: no points", s.Name)
				}
				gone := 0
				for _, l := range s.LeftOut {
					if strings.HasPrefix(l, "Passive:") {
						gone++
					}
				}
				g, w := passiveIDs(got), passiveIDs(want)
				if len(g)+gone != len(w) || gone == 0 && strings.Join(g, " ") != strings.Join(w, " ") {
					t.Errorf("%s: %d passives + %d left out, want %d", s.Name, len(g), gone, len(w))
				}
				checkOrder(t, s.Name, got.Passives, want.Links)
				have := map[string]bool{}
				for _, k := range got.Skills {
					have[k.key()], have[k.ID] = true, true
				}
				for _, k := range want.Skills {
					bare := len(k.Supports) == 0
					if !have[k.key()] && !(bare && (have[k.ID] || strings.Contains(k.ID, "PlayerDefault") || strings.HasSuffix(k.ID, "SkillGemShieldBlock") || strings.Contains(k.ID, "SkillGemParry"))) {
						t.Errorf("%s: missing skill %s", s.Name, k.key())
					}
				}
				texts := map[string]string{}
				for _, sl := range got.Slots {
					texts[sl.ID+string(rune('0'+sl.X))] = sl.Text
				}
				if len(got.Slots) != len(want.Slots) {
					t.Errorf("%s: %d slots, want %d", s.Name, len(got.Slots), len(want.Slots))
				}
				for _, sl := range want.Slots {
					text, socketed, _ := strings.Cut(texts[sl.ID+string(rune('0'+sl.X))], "\n\nSocketed: ")
					if text != sl.Text {
						t.Errorf("%s: %s differs:\n%s\nwant\n%s\n(%s)", s.Name, sl.ID, text, sl.Text, socketed)
					}
				}
			}
		})
	}
}

// Checked against the planner file that was made by hand from the same link.
// The order is checked elsewhere, because it changes with the game's tree data.
func TestMatchesReferenceFile(t *testing.T) {
	t.Parallel()
	_, xml := local(t, "smith96.xml")
	_, b := local(t, "smith96.reference.build")
	var want file
	if err := json.Unmarshal(b, &want); err != nil {
		t.Fatal(err)
	}
	res, err := Run(context.Background(), engineDir, xml)
	if err != nil {
		t.Fatal(err)
	}
	got := reshape(t, res.Stages[0].Build)
	if len(got.Passives) != len(want.Passives) {
		t.Fatalf("%d passives, want %d", len(got.Passives), len(want.Passives))
	}
	if strings.Join(passiveIDs(got), " ") != strings.Join(passiveIDs(want), " ") {
		t.Error("different passives")
	}
	keys := func(f file) (out []string) {
		for _, s := range f.Skills {
			out = append(out, s.key())
		}
		sort.Strings(out)
		return
	}
	if g, w := strings.Join(keys(got), "\n"), strings.Join(keys(want), "\n"); g != w {
		t.Errorf("skills:\n%s\nwant\n%s", g, w)
	}
	wantText := map[string]string{}
	for _, s := range want.Slots {
		wantText[s.ID+string(rune('0'+s.X))] = s.Text
	}
	if len(got.Slots) != len(want.Slots) {
		t.Errorf("%d slots, want %d", len(got.Slots), len(want.Slots))
	}
	for _, s := range got.Slots {
		if !strings.HasPrefix(wantText[s.ID+string(rune('0'+s.X))], s.Text) {
			t.Errorf("%s:\n%s\nwant\n%s", s.ID, s.Text, wantText[s.ID+string(rune('0'+s.X))])
		}
	}
}

func TestUnknownPartsAreListed(t *testing.T) {
	t.Parallel()
	res, err := Run(context.Background(), engineDir, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<PathOfBuilding2>
<Build level="12" className="Ranger" ascendClassName="None" targetVersion="0_1"/>
<Skills activeSkillSet="1"><SkillSet id="1">
<Skill enabled="true" mainActiveSkill="1"><Gem nameSpec="Totally New Gem" level="3" quality="0" enabled="true"/></Skill>
<Skill enabled="false" mainActiveSkill="1"><Gem nameSpec="Spark" skillId="SparkPlayer" level="3" quality="0" enabled="true"/></Skill>
</SkillSet></Skills>
</PathOfBuilding2>`))
	if err != nil {
		t.Fatal(err)
	}
	s := res.Stages[0]
	if !strings.Contains(strings.Join(s.LeftOut, "\n"), "Totally New Gem") {
		t.Errorf("left out: %q", s.LeftOut)
	}
	if len(s.Build.Skills) != 0 {
		t.Errorf("a disabled skill was included: %s", s.Build.Skills)
	}
	if res.SuggestedName() != "Ranger 12" {
		t.Errorf("name %q", res.SuggestedName())
	}
}

func TestBrokenBuildFailsCleanly(t *testing.T) {
	t.Parallel()
	if _, err := Run(context.Background(), engineDir, []byte("<PathOfBuilding2><Build")); err == nil {
		t.Error("no error")
	} else {
		t.Log(err)
	}
}

func TestSampleBuild(t *testing.T) {
	t.Parallel()
	_, xml := local(t, "../sample.xml")
	res, err := Run(context.Background(), engineDir, xml)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Stages) != 2 || res.Stages[0].Name != "Early" || res.Stages[1].Name != "Late" {
		t.Fatalf("%+v", res.Stages)
	}
	late := reshape(t, res.Stages[1].Build)
	if len(late.Skills) != 2 || len(late.Skills[0].Supports) != 1 || late.Skills[1].Text != "Level 9, 20% Quality. Socketed with Cast on Elemental Ailment" {
		t.Errorf("skills: %+v", late.Skills)
	}
	if len(late.Slots) != 1 || !strings.Contains(late.Slots[0].Text, "+25% to Fire Resistance") || !strings.HasSuffix(late.Slots[0].Text, "Socketed: Sample Gem (Ruby): 18% increased Armour") {
		t.Errorf("gear: %+v", late.Slots)
	}
	var order []string
	for _, p := range late.Passives {
		order = append(order, p.ID)
	}
	if got := strings.Join(order, " "); got != "marauder594 melee17 melee18 melee25" {
		t.Errorf("passives: %s", got)
	}
}
