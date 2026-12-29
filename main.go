// Exile Builder turns a Path of Building 2 link into builds for the in-game planner.
package main

import (
	"log"
	"net/http"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"github.com/aharrisaz/exile_builder/internal/app"
	"github.com/aharrisaz/exile_builder/internal/builtin"
	"github.com/aharrisaz/exile_builder/internal/convert"
	"github.com/aharrisaz/exile_builder/internal/pack"
	"github.com/aharrisaz/exile_builder/internal/planner"
	"github.com/aharrisaz/exile_builder/internal/source"
)

const dataURL = "https://github.com/aharrisaz/exile_builder/releases/download/data"

func main() {
	convert.ChildMain()
	if err := run(); err != nil {
		log.Print(err)
		messageBox("Exile Builder couldn't start.\n\n" + err.Error())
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
		Fetcher:  source.New(),
		Folders:  folders,
		IdleExit: 20 * time.Second,
	}
	return a.Serve(func(url string) {
		log.Print("ready")
		if f := os.Getenv("EXILE_BUILDER_URL_FILE"); f != "" { // for tests
			os.WriteFile(f, []byte(url), 0o600)
			return
		}
		openBrowser(url)
	})
}

func openBrowser(url string) {
	op, _ := syscall.UTF16PtrFromString("open")
	u, _ := syscall.UTF16PtrFromString(url)
	r, _, _ := syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW").Call(0,
		uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(u)), 0, 0, 1)
	if r <= 32 {
		messageBox("Couldn't open your browser. Open this address yourself:\n\n" + url)
	}
}

func messageBox(text string) {
	t, _ := syscall.UTF16PtrFromString(text)
	c, _ := syscall.UTF16PtrFromString("Exile Builder")
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(t)), uintptr(unsafe.Pointer(c)), 0)
}
