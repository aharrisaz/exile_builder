package planner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func folders(t *testing.T, files map[string]string) Folders {
	t.Helper()
	d := t.TempDir()
	f := Folders{Builds: filepath.Join(d, "planner"), Backups: filepath.Join(d, "old")}
	os.MkdirAll(f.Builds, 0o755)
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(f.Builds, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func names(t *testing.T, dir string) string {
	t.Helper()
	files, _ := os.ReadDir(dir)
	var all []string
	for _, f := range files {
		all = append(all, f.Name())
	}
	return strings.Join(all, "|")
}

func TestList(t *testing.T) {
	f := folders(t, map[string]string{
		"b.build":      `{"name":"Beta","ascendancy":"Warrior3","author":"me","description":"Hi"}`,
		"a.BUILD":      "\xef\xbb\xbf" + `{"ascendancy":"Witch3b"}`,
		"broken.build": `{"name":`,
		"notes.txt":    "",
	})
	os.Mkdir(filepath.Join(f.Builds, "folder.build"), 0o755)
	got, err := f.List()
	if err != nil || len(got) != 3 {
		t.Fatal(got, err)
	}
	if a := got[0]; a.File != "a.BUILD" || a.Name != "a" || a.Class != "Witch" || !a.Readable || a.Changed.IsZero() {
		t.Errorf("%+v", a)
	}
	if b := got[1]; b.File != "b.build" || b.Name != "Beta" || b.Class != "Warrior" || b.Author != "me" || b.Description != "Hi" {
		t.Errorf("%+v", b)
	}
	if c := got[2]; c.Name != "broken" || c.Readable {
		t.Errorf("%+v", c)
	}
	f.Builds = filepath.Join(f.Builds, "missing")
	if got, err := f.List(); err != nil || got == nil || len(got) != 0 {
		t.Error("a missing folder should be an empty list: ", got, err)
	}
}

func TestDeleteAndRestore(t *testing.T) {
	f := folders(t, map[string]string{"a.build": "one", "b.build": "two"})
	d, err := f.Delete("a.build")
	if err != nil || names(t, f.Builds) != "b.build" || filepath.Dir(d.Backup) != f.Backups {
		t.Fatal(d, err)
	}
	if text, _ := os.ReadFile(d.Backup); string(text) != "one" {
		t.Errorf("backup has %q", text)
	}
	if _, err := f.Delete("a.build"); !errors.Is(err, ErrGone) {
		t.Error(err)
	}
	os.WriteFile(filepath.Join(f.Builds, "a.build"), []byte("newer"), 0o644)
	if err := f.Restore(d); !errors.Is(err, ErrExists) {
		t.Error("restoring replaced a newer build: ", err)
	}
	os.Remove(filepath.Join(f.Builds, "a.build"))
	if err := f.Restore(d); err != nil || names(t, f.Builds) != "a.build|b.build" || names(t, f.Backups) != "" {
		t.Error(err, names(t, f.Builds), names(t, f.Backups))
	}
}

func TestOnlyBuildsInTheFolderCanBeChanged(t *testing.T) {
	f := folders(t, map[string]string{"a.build": "{}", "notes.txt": ""})
	outside := filepath.Join(filepath.Dir(f.Builds), "x.build")
	os.WriteFile(outside, []byte(`{"name":"x"}`), 0o644)
	for _, file := range []string{`..\x.build`, "../x.build", outside, "notes.txt", "", ".", "..", `.\a.build`} {
		if _, err := f.Delete(file); !errors.Is(err, ErrGone) {
			t.Errorf("Delete(%q): %v", file, err)
		}
		if _, err := f.Rename(file, "y"); !errors.Is(err, ErrGone) {
			t.Errorf("Rename(%q): %v", file, err)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Error(err)
	}
}

func TestRename(t *testing.T) {
	const before, after = "{\r\n  \"extra\" : {\"name\":\"inner\"},\n  \"name\" : ", " ,\n \"passives\":[1.50] }\n"
	f := folders(t, map[string]string{"old.build": before + `"o\"ld"` + after, "taken.build": "{}", "broken.build": "{"})
	day := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	os.Chtimes(filepath.Join(f.Builds, "old.build"), day, day)

	if _, err := f.Rename("old.build", "TAKEN"); !errors.Is(err, ErrExists) {
		t.Error(err)
	}
	if _, err := f.Rename("broken.build", "x"); !errors.Is(err, ErrUnreadable) {
		t.Error(err)
	}
	// A new name, then the same with other upper and lower case, then one with the same file name.
	file := "old.build"
	for _, step := range []struct{ name, file, json string }{
		{"New: one", "New- one.build", `"New: one"`},
		{"NEW: one", "NEW- one.build", `"NEW: one"`},
		{"NEW? one", "NEW- one.build", `"NEW? one"`},
	} {
		got, err := f.Rename(file, step.name)
		if err != nil || got != step.file {
			t.Fatal(got, err)
		}
		file = got
		if all := names(t, f.Builds); all != step.file+"|broken.build|taken.build" {
			t.Errorf("%s: folder has %s", step.name, all)
		}
		text, _ := os.ReadFile(filepath.Join(f.Builds, file))
		if string(text) != before+step.json+after {
			t.Errorf("%s: %q", step.name, text)
		}
		if st, _ := os.Stat(filepath.Join(f.Builds, file)); !st.ModTime().Equal(day) {
			t.Errorf("%s: the date changed to %v", step.name, st.ModTime())
		}
	}
}

func TestSetNameWhenThereIsNone(t *testing.T) {
	got, err := setName([]byte("\xef\xbb\xbf{ \"author\": \"me\" }"), "New")
	if want := "\xef\xbb\xbf{\n   \"name\": \"New\", \"author\": \"me\" }"; err != nil || string(got) != want {
		t.Errorf("%q, %v", got, err)
	}
	for _, bad := range []string{"", "[]", "{}", "{} x", `"name"`} {
		if _, err := setName([]byte(bad), "New"); !errors.Is(err, ErrUnreadable) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}
