package planner

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Saved is a build file in the planner folder. It can come from any tool.
type Saved struct {
	File        string    `json:"file"` // its name in the folder, with the extension
	Name        string    `json:"name"`
	Class       string    `json:"class"`
	Author      string    `json:"author"`
	Description string    `json:"description"`
	Changed     time.Time `json:"changed"`
	Readable    bool      `json:"readable"`
}

// Deleted is a build that was moved to Backups.
type Deleted struct {
	File   string // the name it had
	Backup string // where it is now
}

var (
	ErrGone       = errors.New("that build is no longer in the planner folder")
	ErrUnreadable = errors.New("that file isn't a readable build")
)

const extension = ".build"

var byteOrderMark = []byte("\xef\xbb\xbf")

// Ascendancies are saved by their ID, like Warrior3. The letters are the class.
var classPart = regexp.MustCompile(`^[A-Za-z]+`)

// List gives every build in the planner folder, sorted by name.
func (f Folders) List() ([]Saved, error) {
	builds := []Saved{}
	files, err := f.files()
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		s := Saved{File: file, Name: strings.TrimSuffix(file, filepath.Ext(file))}
		path := filepath.Join(f.Builds, file)
		if st, err := os.Stat(path); err == nil {
			s.Changed = st.ModTime()
		}
		var b Build
		if data, err := os.ReadFile(path); err == nil && json.Unmarshal(bytes.TrimPrefix(data, byteOrderMark), &b) == nil {
			s.Readable = true
			if strings.TrimSpace(b.Name) != "" {
				s.Name = b.Name
			}
			s.Class, s.Author, s.Description = classPart.FindString(b.Ascendancy), b.Author, b.Description
		}
		builds = append(builds, s)
	}
	slices.SortStableFunc(builds, func(a, b Saved) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return builds, nil
}

func (f Folders) files() ([]string, error) {
	entries, err := os.ReadDir(f.Builds)
	if err != nil && !os.IsNotExist(err) { // the game makes the folder when it needs it
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(filepath.Ext(e.Name()), extension) {
			files = append(files, e.Name())
		}
	}
	return files, nil
}

// find gives the name as the folder lists it. Only use that one, never the one
// that was asked for, so a wrong name can never reach a file outside the folder.
func (f Folders) find(asked string) (string, error) {
	files, err := f.files()
	if err != nil {
		return "", err
	}
	if i := slices.Index(files, asked); i >= 0 {
		return files[i], nil
	}
	return "", ErrGone
}

// Delete moves a build to Backups.
func (f Folders) Delete(asked string) (Deleted, error) {
	file, err := f.find(asked)
	if err != nil {
		return Deleted{}, err
	}
	backup, err := f.newBackup(strings.TrimSuffix(file, filepath.Ext(file)))
	if err != nil {
		return Deleted{}, err
	}
	return Deleted{file, backup}, os.Rename(filepath.Join(f.Builds, file), backup)
}

// Restore puts a deleted build back, unless its name has been used since.
func (f Folders) Restore(d Deleted) error {
	path := filepath.Join(f.Builds, d.File)
	if _, err := os.Lstat(path); err == nil {
		return ErrExists
	}
	return os.Rename(d.Backup, path)
}

// Rename changes a build's name and file name, and nothing else in the file.
// It returns the new file name.
func (f Folders) Rename(asked, name string) (string, error) {
	file, err := f.find(asked)
	if err != nil {
		return "", err
	}
	path := filepath.Join(f.Builds, file)
	old, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	to := f.Path(name)
	other, err := os.Stat(to)
	same := err == nil && os.SameFile(old, other) // also when only upper and lower case differ
	if err == nil && !same {
		return "", ErrExists
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if data, err = setName(data, name); err != nil {
		return "", err
	}
	if same {
		// Replacing a file keeps the case of its old name, so change that first.
		if err := os.Rename(path, to); err != nil {
			return "", err
		}
	}
	if err := f.write(to, data); err != nil {
		return "", err
	}
	os.Chtimes(to, time.Time{}, old.ModTime())
	if !same {
		if err := os.Remove(path); err != nil {
			os.Remove(to) // better the old one alone than both
			return "", err
		}
	}
	return filepath.Base(to), nil
}

// setName replaces the name in a build file and keeps every other byte.
func setName(data []byte, name string) ([]byte, error) {
	start := len(data) - len(bytes.TrimPrefix(data, byteOrderMark))
	body := data[start:]
	value, err := json.Marshal(name)
	if err != nil {
		return nil, err
	}
	if !json.Valid(body) {
		return nil, ErrUnreadable
	}
	d := json.NewDecoder(bytes.NewReader(body))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return nil, ErrUnreadable
	}
	first := start + int(d.InputOffset())
	if !d.More() {
		return nil, ErrUnreadable
	}
	for d.More() {
		key, err := d.Token()
		if err != nil {
			return nil, ErrUnreadable
		}
		var old json.RawMessage
		if err := d.Decode(&old); err != nil {
			return nil, ErrUnreadable
		}
		if key == "name" {
			end := start + int(d.InputOffset())
			return slices.Concat(data[:end-len(old)], value, data[end:]), nil
		}
	}
	return slices.Concat(data[:first], []byte("\n   \"name\": "), value, []byte(","), data[first:]), nil
}
