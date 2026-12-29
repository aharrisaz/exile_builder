// Package convert turns build XML into planner builds by running the engine in a child process.
package convert

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/aharrisaz/exile_builder/internal/luahost"
	"github.com/aharrisaz/exile_builder/internal/planner"
)

type Stage struct {
	Name             string        `json:"name"`
	Active           bool          `json:"active"`
	Class            string        `json:"class"`
	Ascendancy       string        `json:"ascendancy"`
	Points           int           `json:"points"`
	WeaponSetPoints  int           `json:"weapon_set_points"`
	AscendancyPoints int           `json:"ascendancy_points"`
	LeftOut          []string      `json:"left_out"`
	Notes            []string      `json:"notes"`
	Build            planner.Build `json:"build"`
}

type Result struct {
	Level  int      `json:"level"`
	Stages []Stage  `json:"stages"`
	Unused []string `json:"unused"`
}

// SuggestedName is used when the build doesn't come with a name.
func (r Result) SuggestedName() string {
	who := "Build"
	if len(r.Stages) > 0 {
		s := r.Stages[0]
		for _, t := range r.Stages {
			if t.Active {
				s = t
			}
		}
		who = s.Who()
	}
	return fmt.Sprintf("%s %d", who, r.Level)
}

const childArg = "run-engine"

// ChildMain runs the engine if this process was started for that, and then exits.
// Call it first in main (and in TestMain).
func ChildMain() {
	if len(os.Args) != 5 || os.Args[1] != childArg {
		return
	}
	err := luahost.Run(os.Args[2], "exile/convert.lua", map[string]string{"IN_XML": os.Args[3], "OUT_JSON": os.Args[4]})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(0)
}

var luaPosition = regexp.MustCompile(`^\S+\.lua:\d+: `)

func Run(ctx context.Context, engineDir string, xml []byte) (Result, error) {
	var res Result
	exe, err := os.Executable()
	if err != nil {
		return res, err
	}
	dir, err := os.MkdirTemp("", "exile-builder-")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(dir)
	in, out := filepath.Join(dir, "build.xml"), filepath.Join(dir, "build.json")
	if err := os.WriteFile(in, xml, 0o600); err != nil {
		return res, err
	}
	ctx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, childArg, engineDir, in, out)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return res, errors.New("Converting took too long and was stopped.")
		}
		log.Printf("engine: %s", strings.TrimSpace(stderr.String()))
		msg, _, _ := strings.Cut(strings.TrimSpace(stderr.String()), "\n")
		if msg = luaPosition.ReplaceAllString(msg, ""); msg == "" {
			msg = err.Error()
		}
		return res, fmt.Errorf("Couldn't convert this build. %s", msg)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		return res, err
	}
	if err := json.Unmarshal(b, &res); err != nil {
		return res, err
	}
	if len(res.Stages) == 0 {
		return res, errors.New("This build has no passive tree to convert.")
	}
	return res, nil
}

// Check proves an engine can load and convert a minimal build.
func Check(engineDir string) error {
	r, err := Run(context.Background(), engineDir, []byte(`<?xml version="1.0" encoding="UTF-8"?>
<PathOfBuilding2><Build level="1" className="Warrior" ascendClassName="None" targetVersion="0_1"/></PathOfBuilding2>`))
	if err == nil && r.Stages[0].Class == "" {
		err = errors.New("unexpected result")
	}
	return err
}

// File is stage i ready to save: base is the build's name, link where it came from (may be empty).
func (r Result) File(i int, base, link string) planner.Build {
	s := r.Stages[i]
	b := s.Build
	b.Name = base
	d := s.Who() + "."
	if len(r.Stages) == 1 {
		d = fmt.Sprintf("Level %d %s", r.Level, d)
	} else {
		b.Name += " - " + s.Name
	}
	if link != "" {
		d += " From " + link + "."
	}
	if len(s.LeftOut) > 0 {
		d += " Not included: " + strings.Join(s.LeftOut, "; ") + "."
	}
	b.Description = strings.NewReplacer("{", "", "}", "", "<", "", ">", "").Replace(d)
	return b
}

// Who is the ascendancy, or the class before ascending.
func (s Stage) Who() string {
	if s.Ascendancy != "" {
		return s.Ascendancy
	}
	return s.Class
}
