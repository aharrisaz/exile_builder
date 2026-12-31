package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aharrisaz/exile_builder/internal/planner"
)

func TestManageSavedBuilds(t *testing.T) {
	dir := t.TempDir()
	a := &App{Folders: planner.Folders{Builds: filepath.Join(dir, "p"), Backups: filepath.Join(dir, "b")}}
	for _, name := range []string{"One", "Two", "Three"} {
		if _, _, err := a.Folders.Save(planner.Build{Name: name}, false); err != nil {
			t.Fatal(err)
		}
	}
	type answer struct {
		File, Error, Problem string
		Count                int
		Builds               []planner.Saved
	}
	call := func(method, path, body string) (int, answer) {
		t.Helper()
		w := httptest.NewRecorder()
		a.Handler().ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)))
		var got answer
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		return w.Code, got
	}
	check := func(want string) {
		t.Helper()
		_, got := call("GET", "/api/builds", "")
		var names []string
		for _, b := range got.Builds {
			names = append(names, b.Name)
		}
		if strings.Join(names, ",") != want {
			t.Errorf("have %v, want %s", names, want)
		}
	}
	check("One,Three,Two")
	if code, got := call("POST", "/api/builds/rename", `{"file":"One.build","name":" Uno "}`); code != http.StatusOK || got.File != "Uno.build" {
		t.Error(code, got)
	}
	for body, want := range map[string]int{
		`{"file":"Uno.build","name":"two"}`: http.StatusConflict,
		`{"file":"Uno.build","name":" "}`:   http.StatusUnprocessableEntity,
		`{"file":"One.build","name":"x"}`:   http.StatusInternalServerError,
	} {
		if code, got := call("POST", "/api/builds/rename", body); code != want || got.Error == "" {
			t.Error(body, code, got)
		}
	}
	check("Three,Two,Uno")
	// The second one doesn't exist: the first is still deleted, and can come back.
	if _, got := call("POST", "/api/builds/delete", `{"files":["Two.build","nope.build","Uno.build"]}`); got.Count != 1 || got.Problem == "" {
		t.Error(got)
	}
	check("Three,Uno")
	if _, got := call("POST", "/api/builds/undo", "{}"); got.Count != 1 || got.Problem != "" {
		t.Error(got)
	}
	check("Three,Two,Uno")
	if _, got := call("POST", "/api/builds/delete", `{"files":["Two.build","Uno.build"]}`); got.Count != 2 || got.Problem != "" {
		t.Error(got)
	}
	check("Three")
	if kept, _ := os.ReadDir(a.Folders.Backups); len(kept) != 2 {
		t.Error("backups: ", kept)
	}
	// A new build took one of the names, so only the other comes back.
	a.Folders.Save(planner.Build{Name: "Two", Author: "newer"}, false)
	if _, got := call("POST", "/api/builds/undo", "{}"); got.Count != 1 || got.Problem == "" {
		t.Error(got)
	}
	check("Three,Two,Uno")
}
