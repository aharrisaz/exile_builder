package pack

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func fakeEngine(id string, format int, extra string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	w, _ := z.Create("exile/engine.json")
	json.NewEncoder(w).Encode(Info{ID: id, Format: format})
	if extra != "" {
		z.Create(extra)
	}
	z.Close()
	return b.Bytes()
}

func TestUpdate(t *testing.T) {
	const old, next = "20260101T000000Z", "20260202T000000Z"
	good := fakeEngine(next, Format, "")
	cases := []struct {
		name      string
		info      Info
		zip       []byte
		check     error
		installed bool
	}{
		{"newer", Info{Format: Format, ID: next}, good, nil, true},
		{"same", Info{Format: Format, ID: old}, good, nil, false},
		{"needs new app", Info{Format: Format + 1, ID: next}, good, nil, false},
		{"tampered", Info{Format: Format, ID: next, SHA256: "00"}, good, nil, false},
		{"broken", Info{Format: Format, ID: next}, good, errors.New("does not run"), false},
		{"escapes", Info{Format: Format, ID: next}, fakeEngine(next, Format, "../../evil"), nil, false},
		{"offline", Info{}, nil, nil, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			c.info.File = "engine-" + c.info.ID + ".zip"
			if c.info.SHA256 == "" {
				sum := sha256.Sum256(c.zip)
				c.info.SHA256 = hex.EncodeToString(sum[:])
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case c.zip == nil:
					http.NotFound(w, r)
				case r.URL.Path == "/engine.json":
					json.NewEncoder(w).Encode(c.info)
				default:
					w.Write(c.zip)
				}
			}))
			defer srv.Close()
			s := &Store{Root: t.TempDir(), BaseURL: srv.URL, BuiltIn: fakeEngine(old, Format, ""), Client: srv.Client(), Check: func(string) error { return c.check }}
			installed, err := s.Update(context.Background())
			t.Log(err)
			if installed != c.installed {
				t.Fatalf("installed = %v", installed)
			}
			dir, i, err := s.Current()
			want := old
			if c.installed {
				want = next
			}
			if err != nil || i.ID != want {
				t.Fatalf("using %q in %s, want %q (%v)", i.ID, dir, want, err)
			}
			entries, _ := os.ReadDir(s.Root)
			for _, e := range entries {
				if !validID.MatchString(e.Name()) {
					t.Errorf("left behind %s", e.Name())
				}
			}
		})
	}
}

func TestClean(t *testing.T) {
	const old, now = "20260101T000000Z", "20260202T000000Z"
	s := &Store{Root: t.TempDir()}
	for _, id := range []string{old, now} {
		s.BuiltIn = fakeEngine(id, Format, "")
		if _, _, err := s.Current(); err != nil {
			t.Fatal(err)
		}
	}
	s.Clean()
	entries, _ := os.ReadDir(s.Root)
	if len(entries) != 1 || entries[0].Name() != now {
		t.Errorf("left: %v", entries)
	}
}
