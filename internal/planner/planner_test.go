package planner

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSave(t *testing.T) {
	d := t.TempDir()
	f := Folders{Builds: filepath.Join(d, "a", "b"), Backups: filepath.Join(d, "old")}
	path, backup, err := f.Save(Build{Name: "My: build", Author: "one"}, false)
	if err != nil || backup != "" || filepath.Base(path) != "My- build.build" {
		t.Fatal(path, backup, err)
	}
	if _, _, err := f.Save(Build{Name: "my- BUILD"}, false); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if n := f.FreeName("My: build", func(string) bool { return false }); n != "My: build (2)" {
		t.Error(n)
	}
	_, backup, err = f.Save(Build{Name: "My: build", Author: "two"}, true)
	if err != nil {
		t.Fatal(err)
	}
	old, _ := os.ReadFile(backup)
	now, _ := os.ReadFile(path)
	if !strings.Contains(string(old), `"one"`) || !strings.Contains(string(now), `"two"`) {
		t.Errorf("old %s\nnew %s", old, now)
	}
	left, _ := os.ReadDir(f.Builds)
	if len(left) != 1 {
		t.Errorf("stray files: %v", left)
	}
}

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{"": "Unnamed", `..\..\x`: "..-..-x", "a. ": "a", "CON": "_CON", "Levels 1/2": "Levels 1-2"} {
		if got := FileName(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
