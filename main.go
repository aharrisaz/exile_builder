// Exile Builder turns a Path of Building 2 link into builds for the in-game planner.
package main

import (
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/aharrisaz/exile_builder/internal/app"
	"github.com/aharrisaz/exile_builder/internal/builtin"
	"github.com/aharrisaz/exile_builder/internal/convert"
	"github.com/aharrisaz/exile_builder/internal/pack"
	"github.com/aharrisaz/exile_builder/internal/planner"
	"github.com/aharrisaz/exile_builder/internal/source"
	"github.com/aharrisaz/exile_builder/internal/window"
	"golang.org/x/sys/windows"
)

const dataURL = "https://github.com/aharrisaz/exile_builder/releases/download/data"

func main() {
	convert.ChildMain()
	if err := run(); err != nil {
		log.Print(err)
		messageBox(0, "Exile Builder couldn't start.\n\n"+err.Error(), iconError)
		os.Exit(1)
	}
}

func run() error {
	home := os.Getenv("EXILE_BUILDER_HOME") // for tests
	if home == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return err
		}
		home = filepath.Join(cache, "exile_builder")
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	if f, err := os.Create(filepath.Join(home, "log.txt")); err == nil {
		defer f.Close()
		log.SetOutput(f)
	}
	folders, err := planner.Find()
	if err != nil {
		return err
	}
	if d := os.Getenv("EXILE_BUILDER_DOCUMENTS"); d != "" { // for tests
		folders = planner.Folders{Builds: filepath.Join(d, "BuildPlanner"), Backups: filepath.Join(d, "Exile Builder backups")}
	}
	url := dataURL
	if u := os.Getenv("EXILE_BUILDER_DATA_URL"); u != "" { // for tests
		url = u
	}
	a := &app.App{
		Store: &pack.Store{
			Root: filepath.Join(home, "engines"), BaseURL: url, BuiltIn: builtin.Engine,
			Client: &http.Client{Timeout: 5 * time.Minute}, Check: convert.Check,
		},
		Fetcher: source.New(),
		Folders: folders,
	}
	a.Start()
	err = window.Run(window.Options{
		Title:      "Exile Builder",
		Handler:    a.Handler(),
		DataPath:   filepath.Join(home, "window"),
		Background: [3]uint8{0x08, 0x11, 0x1d}, // --bg in style.css
		Text:       [3]uint8{0xc4, 0xd6, 0xe6},
		Border:     [3]uint8{0x24, 0x3d, 0x56},
		Fatal:      func(text string) { messageBox(0, text, iconError) },
		CanClose: func(w uintptr) bool {
			return !a.Unsaved() || messageBox(w, "Close without saving your changes?", iconWarning|yesNo|secondButton) == yes
		},
	})
	if errors.Is(err, window.ErrNoWebView) {
		if messageBox(0, "Exile Builder needs Microsoft's free WebView2 Runtime, which this PC doesn't have.\n\nOpen Microsoft's download page?", iconWarning|yesNo) == yes {
			return windows.ShellExecute(0, nil, windows.StringToUTF16Ptr("https://developer.microsoft.com/microsoft-edge/webview2/#download"), nil, nil, windows.SW_SHOWNORMAL)
		}
		return nil
	}
	a.Finish()
	return err
}

const (
	yesNo        = 0x04
	iconError    = 0x10
	iconWarning  = 0x30
	secondButton = 0x100 // Enter means No
	yes          = 6
)

func messageBox(owner uintptr, text string, style uint32) int32 {
	r, _ := windows.MessageBox(windows.HWND(owner), windows.StringToUTF16Ptr(text), windows.StringToUTF16Ptr("Exile Builder"), style)
	return r
}
