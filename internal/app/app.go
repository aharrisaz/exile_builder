// Package app serves the page people use, on this computer only.
package app

import (
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aharrisaz/exile_builder/internal/convert"
	"github.com/aharrisaz/exile_builder/internal/edit"
	"github.com/aharrisaz/exile_builder/internal/pack"
	"github.com/aharrisaz/exile_builder/internal/planner"
	"github.com/aharrisaz/exile_builder/internal/source"
)

//go:embed web
var web embed.FS

type App struct {
	Store   *pack.Store
	Fetcher *source.Fetcher
	Folders planner.Folders
	// IdleExit stops the app this long after its last page is closed.
	IdleExit time.Duration

	token string
	host  string

	mu       sync.Mutex
	pages    int
	lastSeen time.Time
	data     dataStatus
	watchers map[chan struct{}]bool
	recent   []*converted // newest last

	converting sync.Mutex
}

type dataStatus struct {
	State string `json:"state"` // checking, updated, current, offline, old_app
	PoB   string `json:"pob"`
	Tree  string `json:"tree"`
}

// Builds from other tabs stay usable until this many newer ones were converted.
const keepRecent = 10

type converted struct {
	id     string
	link   string
	result convert.Result
}

// Serve runs until the page has been closed for IdleExit. ready gets the page's address.
func (a *App) Serve(ready func(url string)) error {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	a.token = randomHex()
	a.host = l.Addr().String()
	a.watchers = map[chan struct{}]bool{}
	a.lastSeen = time.Now().Add(time.Minute) // allow for a slow browser start
	a.data = dataStatus{State: "checking"}
	srv := &http.Server{Handler: a.handler(), ReadHeaderTimeout: 10 * time.Second}
	go a.refreshData()
	go func() {
		for range time.Tick(time.Second) {
			a.mu.Lock()
			idle := a.pages == 0 && time.Since(a.lastSeen) > a.IdleExit
			a.mu.Unlock()
			// Never stop halfway through a conversion or a save.
			if idle && a.converting.TryLock() {
				srv.Close()
				return
			}
		}
	}()
	ready("http://" + a.host + "/?key=" + a.token)
	if err := srv.Serve(l); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func randomHex() string {
	b := make([]byte, 16)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// Other websites open in the same browser must not be able to use this app:
// the Host check stops DNS tricks and the key is only known to our own page.
func (a *App) handler() http.Handler {
	static, _ := fs.Sub(web, "web")
	mux := http.NewServeMux()
	mux.Handle("GET /", http.FileServerFS(static))
	api := func(pattern string, h http.HandlerFunc) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			key := r.Header.Get("X-Key")
			if key == "" {
				key = r.URL.Query().Get("key")
			}
			if key != a.token {
				fail(w, http.StatusForbidden, "This page is out of date. Open Exile Builder again.")
				return
			}
			h(w, r)
		})
	}
	api("GET /api/events", a.events)
	api("POST /api/convert", a.convert)
	api("POST /api/save", a.save)
	api("POST /api/open-folder", a.openFolder)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != a.host {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, msg string) {
	reply(w, status, map[string]string{"error": msg})
}

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<20)).Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "That was too long or not readable.")
		return false
	}
	return true
}

// events keeps a connection open so the app knows the page is still there, and
// tells the page how the game data check went.
func (a *App) events(w http.ResponseWriter, r *http.Request) {
	changed := make(chan struct{}, 1)
	a.mu.Lock()
	a.pages++
	a.watchers[changed] = true
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.pages--
		a.lastSeen = time.Now()
		delete(a.watchers, changed)
		a.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	rc := http.NewResponseController(w)
	beat := time.NewTicker(15 * time.Second)
	defer beat.Stop()
	for {
		a.mu.Lock()
		b, _ := json.Marshal(a.data)
		a.mu.Unlock()
		if _, err := w.Write([]byte("data: " + string(b) + "\n\n")); err != nil || rc.Flush() != nil {
			return
		}
		select {
		case <-r.Context().Done():
			return
		case <-changed:
		case <-beat.C:
		}
	}
}

func (a *App) setData(state string, i pack.Info) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.data = dataStatus{state, i.PoB, i.Tree}
	for c := range a.watchers {
		select {
		case c <- struct{}{}:
		default:
		}
	}
}

func (a *App) refreshData() {
	_, info, err := a.Store.Current()
	if err != nil {
		log.Print("engine: ", err)
	}
	a.setData("checking", info)
	a.Store.Clean()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	updated, err := a.Store.Update(ctx)
	state := "current"
	switch {
	case errors.Is(err, pack.ErrNeedsNewApp):
		state = "old_app"
	case err != nil:
		log.Print("game data update: ", err)
		state = "offline"
	case updated:
		state = "updated"
	}
	if _, now, err := a.Store.Current(); err == nil {
		info = now
	}
	a.setData(state, info)
}

type stageView struct {
	Name       string   `json:"name"`
	Class      string   `json:"class"`
	Points     int      `json:"points"`
	SetPoints  int      `json:"set_points"`
	Ascendancy int      `json:"ascendancy_points"`
	LeftOut    []string `json:"left_out"`
	Notes      []string `json:"notes"`
	// Names of the passives, in the same order as their notes in Edit.
	Passives []string   `json:"passives"`
	Edit     edit.Stage `json:"edit"`
}

func (a *App) convert(w http.ResponseWriter, r *http.Request) {
	var req struct{ Input string }
	if !read(w, r, &req) {
		return
	}
	a.converting.Lock()
	defer a.converting.Unlock()
	xml, link, err := a.Fetcher.Resolve(r.Context(), req.Input)
	if err != nil {
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	dir, _, err := a.Store.Current()
	if err != nil {
		log.Print("engine: ", err)
		fail(w, http.StatusInternalServerError, "Couldn't unpack the game data. Check that this PC has free disk space.")
		return
	}
	res, err := convert.Run(r.Context(), dir, xml)
	if err != nil {
		log.Print("convert: ", err)
		fail(w, http.StatusUnprocessableEntity, err.Error())
		return
	}
	c := &converted{id: randomHex(), link: link, result: res}
	a.mu.Lock()
	a.recent = append(a.recent, c)
	if len(a.recent) > keepRecent {
		a.recent = a.recent[1:]
	}
	a.mu.Unlock()
	views := []stageView{}
	for _, s := range res.Stages {
		e, err := edit.View(s)
		if err != nil {
			log.Print("edit: ", err)
			fail(w, http.StatusInternalServerError, "Couldn't read the converted build.")
			return
		}
		class := s.Ascendancy
		if class == "" {
			class = s.Class
		}
		views = append(views, stageView{s.Name, class, s.Points, s.WeaponSetPoints, s.AscendancyPoints,
			s.LeftOut, s.Notes, s.PassiveNames, e})
	}
	reply(w, http.StatusOK, map[string]any{
		"id": c.id, "name": res.SuggestedName(), "level": res.Level, "stages": views, "unused": res.Unused, "catalog": res.Catalog, "folder": a.Folders.Builds,
	})
}

func (a *App) save(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID     string
		Name   string
		Stages []struct {
			From int // the converted stage this one started as
			Save bool
			edit.Stage
		}
		OnConflict string `json:"on_conflict"` // "", replace or rename
	}
	if !read(w, r, &req) {
		return
	}
	a.converting.Lock()
	defer a.converting.Unlock()
	a.mu.Lock()
	var c *converted
	for _, r := range a.recent {
		if r.id == req.ID {
			c = r
		}
	}
	a.mu.Unlock()
	if c == nil {
		fail(w, http.StatusConflict, "This build was replaced by a newer one. Convert it again.")
		return
	}
	base := strings.TrimSpace(req.Name)
	if base == "" {
		fail(w, http.StatusUnprocessableEntity, "Give the build a name first.")
		return
	}
	used := map[string]bool{}
	taken := func(name string) bool { return used[strings.ToLower(planner.FileName(name))] }
	var builds []planner.Build
	conflicts := []string{}
	for _, s := range req.Stages {
		if !s.Save {
			continue
		}
		if s.From < 0 || s.From >= len(c.result.Stages) {
			fail(w, http.StatusBadRequest, "That stage doesn't exist.")
			return
		}
		b, edited, err := edit.Apply(c.result.Stages[s.From], c.result.Catalog, s.Stage)
		if err != nil {
			fail(w, http.StatusUnprocessableEntity, "Couldn't save the changes: "+err.Error()+".")
			return
		}
		b.Name = base
		if len(req.Stages) > 1 { // one-stage builds just use the build's name
			stage := strings.TrimSpace(s.Name)
			if stage == "" {
				fail(w, http.StatusUnprocessableEntity, "Give every stage a name first.")
				return
			}
			b.Name = base + " - " + stage
		}
		if a.Folders.Exists(b.Name) {
			conflicts = append(conflicts, planner.FileName(b.Name))
			if req.OnConflict == "rename" {
				b.Name = a.Folders.FreeName(b.Name, taken)
			}
		}
		if taken(b.Name) { // two stage names that differ only in characters Windows doesn't allow
			b.Name = a.Folders.FreeName(b.Name, taken)
		}
		used[strings.ToLower(planner.FileName(b.Name))] = true
		b.Description = describe(c, s.From, edited)
		builds = append(builds, b)
	}
	if len(builds) == 0 {
		fail(w, http.StatusUnprocessableEntity, "Tick at least one stage to save.")
		return
	}
	if len(conflicts) > 0 && req.OnConflict == "" {
		reply(w, http.StatusConflict, map[string]any{"conflicts": conflicts})
		return
	}
	saved, backups := []string{}, 0
	for _, b := range builds {
		_, backup, err := a.Folders.Save(b, req.OnConflict == "replace")
		if err != nil {
			log.Print("save: ", err)
			msg := "Couldn't save \"" + b.Name + "\": " + err.Error()
			if len(saved) > 0 {
				msg += ". Already saved: " + strings.Join(saved, ", ")
			}
			fail(w, http.StatusInternalServerError, msg)
			return
		}
		saved = append(saved, planner.FileName(b.Name))
		if backup != "" {
			backups++
		}
	}
	out := map[string]any{"saved": saved, "folder": a.Folders.Builds}
	if backups > 0 {
		out["backups"] = a.Folders.Backups
	}
	reply(w, http.StatusOK, out)
}

func describe(c *converted, i int, edited bool) string {
	s := c.result.Stages[i]
	who := s.Ascendancy
	if who == "" {
		who = s.Class
	}
	d := who + "."
	if len(c.result.Stages) == 1 {
		d = "Level " + strconv.Itoa(c.result.Level) + " " + d
	}
	if c.link != "" {
		d += " From " + c.link + "."
	}
	if edited {
		d += " Changed in Exile Builder."
	}
	if len(s.LeftOut) > 0 {
		d += " Not included: " + strings.Join(s.LeftOut, "; ") + "."
	}
	return strings.NewReplacer("{", "", "}", "", "<", "", ">", "").Replace(d)
}

func (a *App) openFolder(w http.ResponseWriter, r *http.Request) {
	if err := os.MkdirAll(a.Folders.Builds, 0o755); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := exec.Command("explorer.exe", a.Folders.Builds).Start(); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, http.StatusOK, map[string]bool{"ok": true})
}
