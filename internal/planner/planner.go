// Package planner knows the in-game planner's files: their shape, names and folder.
package planner

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"
)

// Build is one .build file.
type Build struct {
	Name        string            `json:"name"`
	Ascendancy  string            `json:"ascendancy,omitempty"`
	Author      string            `json:"author,omitempty"`
	Description string            `json:"description,omitempty"`
	Passives    []json.RawMessage `json:"passives"`
	Skills      []json.RawMessage `json:"skills"`
	Slots       []json.RawMessage `json:"inventory_slots"`
}

var badChars = regexp.MustCompile(`[\\/:*?"<>|\x00-\x1f]`)
var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com\d|lpt\d)(\.|$)`)
var dots = regexp.MustCompile(`\.{2,}`)

// FileName makes a build name safe for Windows, without the extension.
func FileName(name string) string {
	name = strings.TrimRight(strings.TrimSpace(dots.ReplaceAllString(badChars.ReplaceAllString(name, "-"), ".")), ". ")
	for utf8.RuneCountInString(name) > 120 {
		_, n := utf8.DecodeLastRuneInString(name)
		name = strings.TrimRight(name[:len(name)-n], ". ")
	}
	if name == "" {
		name = "Unnamed"
	}
	if reserved.MatchString(name) {
		name = "_" + name
	}
	// The steps above already make this safe. Check it anyway, so that a mistake
	// in them can never reach outside the planner folder.
	if strings.Contains(name, "..") {
		return "Unnamed"
	}
	if !filepath.IsLocal(name) {
		return "Unnamed"
	}
	return name
}

// Folders are where builds go and where replaced ones are kept.
type Folders struct{ Builds, Backups string }

// Find locates the game's folder, also when Documents has been moved (OneDrive does that).
func Find() (Folders, error) {
	var docs []string
	if d := knownDocuments(); d != "" {
		docs = append(docs, d)
	}
	if home, err := os.UserHomeDir(); err == nil {
		docs = append(docs, filepath.Join(home, "Documents"))
	}
	if len(docs) == 0 {
		return Folders{}, errors.New("couldn't find your Documents folder")
	}
	pick := docs[0]
	for _, d := range docs {
		if st, err := os.Stat(filepath.Join(d, "My Games", "Path of Exile 2")); err == nil && st.IsDir() {
			pick = d
			break
		}
	}
	return Folders{
		Builds:  filepath.Join(pick, "My Games", "Path of Exile 2", "BuildPlanner"),
		Backups: filepath.Join(pick, "Exile Builder backups"),
	}, nil
}

func knownDocuments() string {
	// FOLDERID_Documents
	id := syscall.GUID{Data1: 0xFDD39AD0, Data2: 0x238F, Data3: 0x46AF, Data4: [8]byte{0xAD, 0xB4, 0x6C, 0x85, 0x48, 0x03, 0x69, 0xC7}}
	var p *uint16
	r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("SHGetKnownFolderPath").Call(
		uintptr(unsafe.Pointer(&id)), 0, 0, uintptr(unsafe.Pointer(&p)))
	defer syscall.NewLazyDLL("ole32.dll").NewProc("CoTaskMemFree").Call(uintptr(unsafe.Pointer(p)))
	if r != 0 || p == nil {
		return ""
	}
	return syscall.UTF16ToString(unsafe.Slice(p, 32768)[:strlen16(p)])
}

func strlen16(p *uint16) int {
	n := 0
	for *(*uint16)(unsafe.Add(unsafe.Pointer(p), n*2)) != 0 {
		n++
	}
	return n
}

// Path is where a build with this name is saved.
func (f Folders) Path(name string) string { return filepath.Join(f.Builds, FileName(name)+extension) }

func (f Folders) Exists(name string) bool {
	_, err := os.Lstat(f.Path(name))
	return err == nil
}

// FreeName adds " (2)", " (3)"... until the name is unused and not in taken.
func (f Folders) FreeName(name string, taken func(string) bool) string {
	for n := 2; ; n++ {
		try := fmt.Sprintf("%s (%d)", name, n)
		if !f.Exists(try) && !taken(try) {
			return try
		}
	}
}

var ErrExists = errors.New("a build with that name already exists")

// Save writes b under its name. An existing file is only replaced when replace is
// set, and is copied to Backups first. It returns the backup's path, if any.
func (f Folders) Save(b Build, replace bool) (path, backup string, err error) {
	path = f.Path(b.Name)
	data, err := json.MarshalIndent(b, "", "   ")
	if err != nil {
		return path, "", err
	}
	if err := os.MkdirAll(f.Builds, 0o755); err != nil {
		return path, "", err
	}
	old, err := os.ReadFile(path)
	if err == nil {
		if !replace {
			return path, "", ErrExists
		}
		if backup, err = f.newBackup(FileName(b.Name)); err != nil {
			return path, "", err
		}
		if err := os.WriteFile(backup, old, 0o644); err != nil {
			return path, "", err
		}
	} else if !os.IsNotExist(err) {
		return path, "", err
	}
	return path, backup, f.write(path, data)
}

// newBackup picks a place in Backups for a build with this file name.
func (f Folders) newBackup(name string) (string, error) {
	stamp := time.Now().Format("2006-01-02 150405.000")
	return filepath.Join(f.Backups, fmt.Sprintf("%s - %s%s", name, stamp, extension)), os.MkdirAll(f.Backups, 0o755)
}

// write puts a whole file in place at once, so the game never sees half of one.
func (f Folders) write(path string, data []byte) error {
	tmp, err := os.CreateTemp(f.Builds, "saving-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
