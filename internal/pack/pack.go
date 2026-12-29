// Package pack manages the engine: a trimmed copy of Path of Building's Lua code
// and game data. One is built into the app; newer ones are downloaded.
package pack

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Format is raised when a new engine needs a new app to run it.
const Format = 1

// PublishedURL is the GitHub release that cmd/pack -publish uploads to.
const PublishedURL = "https://github.com/aharrisaz/exile_builder/releases/download/data"

const maxZip, maxUnpacked = 200 << 20, 1 << 30

// Info describes an engine. File and SHA256 are only set in the published engine.json.
type Info struct {
	Format int    `json:"format"`
	ID     string `json:"id"` // UTC build time, so newer engines sort higher
	PoB    string `json:"pob"`
	Tree   string `json:"tree"`
	File   string `json:"file,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

var validID = regexp.MustCompile(`^\d{8}T\d{6}Z$`)
var validFile = regexp.MustCompile(`^engine-[0-9TZ]+\.zip$`)

type Store struct {
	Root    string // engines live in Root/<id>
	BaseURL string // where engine.json is published
	BuiltIn []byte // the engine zip inside the app
	Client  *http.Client
	Check   func(dir string) error // proves a downloaded engine works before it is used

	mu sync.Mutex
}

// Current returns the newest usable engine, unpacking the built-in one if needed.
func (s *Store) Current() (string, Info, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.current()
}

func (s *Store) current() (string, Info, error) {
	builtIn, err := zipInfo(s.BuiltIn)
	if err != nil {
		return "", Info{}, err
	}
	best, dir := builtIn, ""
	entries, _ := os.ReadDir(s.Root)
	for _, e := range entries {
		if !e.IsDir() || !validID.MatchString(e.Name()) {
			continue
		}
		d := filepath.Join(s.Root, e.Name())
		b, err := os.ReadFile(filepath.Join(d, "exile", "engine.json"))
		var i Info
		if err != nil || json.Unmarshal(b, &i) != nil || i.Format != Format || i.ID != e.Name() {
			continue
		}
		if i.ID > best.ID || (i.ID == best.ID && dir == "") {
			best, dir = i, d
		}
	}
	if dir == "" {
		dir, err = s.unpack(s.BuiltIn, best, nil)
	}
	return dir, best, err
}

// Update downloads a newer engine if one is published. It reports whether it installed one.
func (s *Store) Update(ctx context.Context) (bool, error) {
	_, have, err := s.Current()
	if err != nil {
		return false, err
	}
	b, err := s.get(ctx, "engine.json", 1<<16)
	if err != nil {
		return false, err
	}
	var want Info
	if err := json.Unmarshal(b, &want); err != nil {
		return false, err
	}
	if !validID.MatchString(want.ID) || !validFile.MatchString(want.File) {
		return false, errors.New("the published engine.json is not valid")
	}
	if want.ID <= have.ID {
		return false, nil
	}
	if want.Format != Format {
		return false, ErrNeedsNewApp
	}
	z, err := s.get(ctx, want.File, maxZip)
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256(z)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), want.SHA256) {
		return false, errors.New("the downloaded data did not match its checksum")
	}
	inside, err := zipInfo(z)
	if err != nil {
		return false, err
	}
	if inside.ID != want.ID || inside.Format != Format {
		return false, errors.New("the downloaded data is not the version it claims to be")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err = s.unpack(z, inside, s.Check)
	return err == nil, err
}

var ErrNeedsNewApp = errors.New("the newest game data needs a newer version of this app")

func (s *Store) get(ctx context.Context, name string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", s.BaseURL+"/"+name, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "exile_builder")
	resp, err := s.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", name, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(b)) > limit {
		err = fmt.Errorf("%s is too large", name)
	}
	return b, err
}

func zipInfo(z []byte) (Info, error) {
	var i Info
	r, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	if err != nil {
		return i, err
	}
	f, err := r.Open("exile/engine.json")
	if err != nil {
		return i, err
	}
	defer f.Close()
	if err := json.NewDecoder(f).Decode(&i); err != nil {
		return i, err
	}
	if !validID.MatchString(i.ID) {
		return i, errors.New("engine has no valid id")
	}
	return i, nil
}

// unpack extracts next to the final folder and renames, so a folder with a valid name is always complete.
func (s *Store) unpack(z []byte, info Info, check func(string) error) (string, error) {
	final := filepath.Join(s.Root, info.ID)
	if err := os.MkdirAll(s.Root, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(s.Root, "unpacking-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)
	r, err := zip.NewReader(bytes.NewReader(z), int64(len(z)))
	if err != nil {
		return "", err
	}
	var total int64
	for _, f := range r.File {
		if !filepath.IsLocal(f.Name) || !f.Mode().IsRegular() {
			return "", fmt.Errorf("unexpected entry %q in engine", f.Name)
		}
		n, err := extract(f, filepath.Join(tmp, f.Name), maxUnpacked-total)
		if err != nil {
			return "", err
		}
		total += n
	}
	if check != nil {
		if err := check(tmp); err != nil {
			return "", fmt.Errorf("the new game data failed its check: %w", err)
		}
	}
	// Antivirus scanners can hold new files open for a moment.
	for try := 0; ; try++ {
		if err = os.Rename(tmp, final); err == nil {
			return final, nil
		}
		if _, statErr := os.Stat(filepath.Join(final, "exile", "engine.json")); statErr == nil {
			return final, nil // another copy of the app got there first
		}
		if try == 20 {
			return "", err
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func extract(f *zip.File, to string, limit int64) (int64, error) {
	if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
		return 0, err
	}
	in, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(in, limit+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > limit {
		err = errors.New("engine is too large")
	}
	return n, err
}

// Clean removes engines older than the current one and leftovers of interrupted
// updates. A folder that another copy of the app is using can't be renamed, so it stays.
func (s *Store) Clean() {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, now, err := s.current()
	if err != nil {
		return
	}
	entries, _ := os.ReadDir(s.Root)
	for _, e := range entries {
		dir := filepath.Join(s.Root, e.Name())
		if validID.MatchString(e.Name()) && e.Name() < now.ID {
			trash := filepath.Join(s.Root, "unpacking-old-"+e.Name())
			if os.Rename(dir, trash) == nil {
				os.RemoveAll(trash)
			}
		} else if i, err := e.Info(); err == nil && strings.HasPrefix(e.Name(), "unpacking-") && time.Since(i.ModTime()) > 24*time.Hour {
			os.RemoveAll(dir)
		}
	}
}
