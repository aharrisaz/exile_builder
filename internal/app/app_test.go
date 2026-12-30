package app

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aharrisaz/exile_builder/internal/builtin"
	"github.com/aharrisaz/exile_builder/internal/convert"
	"github.com/aharrisaz/exile_builder/internal/edit"
	"github.com/aharrisaz/exile_builder/internal/pack"
	"github.com/aharrisaz/exile_builder/internal/planner"
	"github.com/aharrisaz/exile_builder/internal/source"
)

var store *pack.Store

func TestMain(m *testing.M) {
	convert.ChildMain()
	root, err := os.MkdirTemp("", "exile-app-")
	if err != nil {
		panic(err)
	}
	store = &pack.Store{Root: root, BuiltIn: builtin.Engine}
	if _, _, err := store.Current(); err != nil {
		panic(err)
	}
	code := m.Run()
	os.RemoveAll(root)
	os.Exit(code)
}

func TestGameDataWaitsForNews(t *testing.T) {
	a := &App{}
	ask := func(seen string) chan dataStatus {
		got := make(chan dataStatus, 1)
		go func() {
			w := httptest.NewRecorder()
			a.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/api/data?seen="+seen, nil))
			var d dataStatus
			json.Unmarshal(w.Body.Bytes(), &d)
			got <- d
		}()
		return got
	}
	first := ask("0")
	a.setData("checking", pack.Info{Tree: "0_4"})
	if d := <-first; d.State != "checking" || d.Version != 1 || d.Tree != "0_4" {
		t.Error(d)
	}
	second := ask("1")
	select {
	case d := <-second:
		t.Error("answered without news: ", d)
	case <-time.After(50 * time.Millisecond):
	}
	a.setData("current", pack.Info{})
	if d := <-second; d.State != "current" || d.Version != 2 {
		t.Error(d)
	}
}

type sentStage struct {
	From int  `json:"from"`
	Save bool `json:"save"`
	edit.Stage
}

func TestEditAndSave(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := &App{Store: store, Fetcher: source.New(), Folders: planner.Folders{Builds: filepath.Join(dir, "p"), Backups: filepath.Join(dir, "b")}}
	h := a.Handler()
	post := func(path string, body, out any) int {
		t.Helper()
		b, _ := json.Marshal(body)
		r := httptest.NewRequest("POST", path, bytes.NewReader(b))
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if err := json.Unmarshal(w.Body.Bytes(), out); err != nil {
			t.Fatal(err)
		}
		return w.Code
	}
	xml, err := os.ReadFile("../../testdata/sample.xml")
	if err != nil {
		t.Fatal(err)
	}
	var z bytes.Buffer
	zw := zlib.NewWriter(&z)
	zw.Write(xml)
	zw.Close()

	var got struct {
		ID      string
		Error   string
		Catalog convert.Catalog
		Stages  []stageView
	}
	if code := post("/api/convert", map[string]string{"input": base64.URLEncoding.EncodeToString(z.Bytes())}, &got); code != http.StatusOK {
		t.Fatal(code, got.Error)
	}
	for _, s := range got.Stages {
		if len(s.Passives) != len(s.Edit.Passives) {
			t.Errorf("%s: %d passive names for %d passives", s.Name, len(s.Passives), len(s.Edit.Passives))
		}
	}
	comet, crown := "", convert.Item{}
	for _, g := range got.Catalog.Gems {
		if g.Name == "Comet" && !g.Hidden && !g.Support {
			comet = g.ID
		}
	}
	for _, i := range got.Catalog.Items {
		if i.Name == "Black Sun Crest" {
			crown = i
		}
	}
	if comet == "" || crown.Place != "Helmet" || crown.Base == "" || len(crown.Mods) == 0 {
		t.Fatalf("catalog: comet %q, unique %+v", comet, crown)
	}

	early, late := sentStage{0, false, got.Stages[0].Edit}, sentStage{1, true, got.Stages[1].Edit}
	mine := late
	mine.Name = "Mine"
	mine.Skills = []edit.Skill{{ID: comet, Text: "First"}}
	mine.Gear = append([]edit.Gear{{ID: "Helm1", Text: crown.Name + "\n" + crown.Base, Pick: "unique"}}, late.Gear...)
	var saved struct {
		Saved []string
		Error string
	}
	req := map[string]any{"id": got.ID, "name": "Test", "stages": []sentStage{early, late, mine}}
	if code := post("/api/save", req, &saved); code != http.StatusOK || strings.Join(saved.Saved, ",") != "Test - Late,Test - Mine" {
		t.Fatal(code, saved)
	}
	b, _ := os.ReadFile(filepath.Join(dir, "p", "Test - Mine.build"))
	var f planner.Build
	json.Unmarshal(b, &f)
	if len(f.Skills) != 1 || !strings.Contains(string(f.Skills[0]), "SkillGemComet") || len(f.Slots) != 2 || !strings.Contains(f.Description, "Changed in Exile Builder") {
		t.Errorf("saved %s", b)
	}
	b, _ = os.ReadFile(filepath.Join(dir, "p", "Test - Late.build"))
	if strings.Contains(string(b), "Changed in") {
		t.Error("an untouched stage is marked as changed")
	}
	mine.Skills[0].ID = "nope"
	if code := post("/api/save", req, &saved); code != http.StatusUnprocessableEntity {
		t.Errorf("an unknown gem gave %d", code)
	}
}

// Saving without editing must give exactly what the converter made.
func TestUntouchedBuildsAreSavedAsConverted(t *testing.T) {
	for _, name := range []string{"sample.xml", "local/smith96.xml", "local/old_tree.xml", "local/six_stages.xml", "local/shared_sets.xml"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			xml, err := os.ReadFile(filepath.Join("../../testdata", name))
			if err != nil {
				t.Skip("needs the local sample ", name)
			}
			dir, _, _ := store.Current()
			res, err := convert.Run(context.Background(), dir, xml)
			if err != nil {
				t.Fatal(err)
			}
			known := map[string]bool{}
			for _, g := range res.Catalog.Gems {
				known[g.ID] = true
			}
			for _, s := range res.Stages {
				v, err := edit.View(s)
				if err != nil {
					t.Fatal(err)
				}
				if len(s.PassiveNames) != len(v.Passives) {
					t.Errorf("%s: %d names for %d passives", s.Name, len(s.PassiveNames), len(v.Passives))
				}
				for _, k := range v.Skills {
					if !known[k.ID] {
						t.Errorf("%s: %s has no name", s.Name, k.ID)
					}
				}
				for _, g := range v.Gear {
					if strings.Contains(g.Text, "<rgb") || strings.ContainsAny(g.Text, "{}") {
						t.Errorf("%s: style codes in %q", s.Name, g.Text)
					}
				}
				b, changed, err := edit.Apply(s, res.Catalog, v)
				if err != nil || changed || !reflect.DeepEqual(b, s.Build) {
					t.Errorf("%s: changed %v, err %v", s.Name, changed, err)
				}
			}
		})
	}
}
