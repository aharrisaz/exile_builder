package app

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/aharrisaz/exile_builder/internal/planner"
)

// library lists the builds that are in the planner now.
func (a *App) library(w http.ResponseWriter, r *http.Request) {
	builds, err := a.Folders.List()
	if err != nil {
		log.Print("list: ", err)
		fail(w, http.StatusInternalServerError, "Couldn't read the planner folder: "+err.Error())
		return
	}
	reply(w, http.StatusOK, map[string]any{"builds": builds, "folder": a.Folders.Builds, "backups": a.Folders.Backups})
}

func (a *App) rename(w http.ResponseWriter, r *http.Request) {
	var req struct{ File, Name string }
	if !read(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		fail(w, http.StatusUnprocessableEntity, "Give the build a name first.")
		return
	}
	a.working.Lock()
	defer a.working.Unlock()
	file, err := a.Folders.Rename(req.File, name)
	switch {
	case errors.Is(err, planner.ErrExists):
		fail(w, http.StatusConflict, "You already have \""+planner.FileName(name)+"\" in the planner. Pick another name.")
	case err != nil:
		log.Print("rename: ", err)
		fail(w, http.StatusInternalServerError, "Couldn't rename it: "+err.Error()+".")
	default:
		reply(w, http.StatusOK, map[string]string{"file": file})
	}
}

// remove moves builds to the backups folder and remembers them, for undo.
func (a *App) remove(w http.ResponseWriter, r *http.Request) {
	var req struct{ Files []string }
	if !read(w, r, &req) {
		return
	}
	a.working.Lock()
	defer a.working.Unlock()
	var done []planner.Deleted
	problem := ""
	for _, file := range req.Files {
		d, err := a.Folders.Delete(file)
		if err != nil {
			log.Print("delete: ", err)
			problem = "Couldn't delete \"" + file + "\": " + err.Error() + "."
			break
		}
		done = append(done, d)
	}
	if len(done) > 0 {
		a.deleted = done
	}
	reply(w, http.StatusOK, map[string]any{"count": len(done), "problem": problem})
}

// undo puts back what the last delete took away.
func (a *App) undo(w http.ResponseWriter, r *http.Request) {
	a.working.Lock()
	defer a.working.Unlock()
	var left []planner.Deleted
	problem := ""
	count := 0
	for _, d := range a.deleted {
		if err := a.Folders.Restore(d); err != nil {
			log.Print("undo: ", err)
			problem = "Couldn't put back \"" + d.File + "\": " + err.Error() + "."
			left = append(left, d)
			continue
		}
		count++
	}
	a.deleted = left
	reply(w, http.StatusOK, map[string]any{"count": count, "problem": problem})
}
