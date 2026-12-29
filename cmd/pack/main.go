// Command pack builds internal/builtin/engine.zip from Path of Building 2: either
// an installed copy or a checkout of its repository. With -dist it also writes the
// files that installed apps download.
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/aharrisaz/exile_builder/internal/pack"
)

func main() {
	log.SetFlags(0)
	pob := flag.String("pob", `..\PathOfBuilding-PoE2`, "Path of Building 2 folder")
	dist := flag.String("dist", "", "also write the downloadable data files to this folder")
	flag.Parse()

	out := filepath.Join("internal", "builtin", "engine.zip")
	info, err := build(*pob, out)
	if err != nil {
		log.Fatal(err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Built %s: Path of Building %s, tree %s, %.1f MB\n", out, info.PoB, info.Tree, float64(len(b))/1e6)
	if *dist == "" {
		return
	}
	sum := sha256.Sum256(b)
	info.File, info.SHA256 = "engine-"+info.ID+".zip", hex.EncodeToString(sum[:])
	j, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(*dist, 0o755); err != nil {
		log.Fatal(err)
	}
	for name, data := range map[string][]byte{info.File: b, "engine.json": j} {
		if err := os.WriteFile(filepath.Join(*dist, name), data, 0o644); err != nil {
			log.Fatal(err)
		}
	}
}

func build(pob, out string) (pack.Info, error) {
	info := pack.Info{Format: pack.Format, ID: time.Now().UTC().Format("20060102T150405Z")}
	manifest, err := os.ReadFile(filepath.Join(pob, "manifest.xml"))
	if err != nil {
		return info, fmt.Errorf("no Path of Building 2 in %s (use -pob): %w", pob, err)
	}
	if m := regexp.MustCompile(`<Version[^>]*number="([^"]+)"`).FindSubmatch(manifest); m != nil {
		info.PoB = string(m[1])
	}
	// An installed copy keeps everything in one folder; the repository spreads it out.
	roots := []string{pob}
	if _, err := os.Stat(filepath.Join(pob, "src", "Launch.lua")); err == nil {
		roots = []string{filepath.Join(pob, "src"), filepath.Join(pob, "runtime"), pob}
	}
	find := func(name string) (string, error) {
		for _, r := range roots {
			if p := filepath.Join(r, name); exists(p) {
				return p, nil
			}
		}
		return "", fmt.Errorf("%s is missing from %s", name, pob)
	}
	files := map[string]string{} // name in the pack -> file on disk
	for _, name := range []string{"Launch.lua", "GameVersions.lua", "UpdateCheck.lua", "manifest.xml", "changelog.txt", "help.txt",
		"LICENSE.md", "lua51.dll", "lua-utf8.dll", "vcruntime140.dll"} {
		if files[name], err = find(name); err != nil {
			return info, err
		}
	}
	for _, dir := range []string{"Data", "Classes", "Modules", "lua", "TreeData"} {
		from, err := find(dir)
		if err != nil {
			return info, err
		}
		err = filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".lua") {
				rel, _ := filepath.Rel(from, p)
				rel = filepath.Join(dir, rel)
				files[rel] = p
				if t := treeFile.FindStringSubmatch(rel); t != nil {
					info.Tree = t[1] + "." + t[2] // folders are walked in order, so the last is the newest
				}
			}
			return err
		})
		if err != nil {
			return info, err
		}
	}
	tmp := out + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return info, err
	}
	defer os.Remove(tmp)
	defer f.Close()
	z := zip.NewWriter(f)
	add := func(name string, b []byte) error {
		w, err := z.Create(filepath.ToSlash(name))
		if err == nil {
			_, err = w.Write(b)
		}
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		b, err := os.ReadFile(files[name])
		if err != nil {
			return info, err
		}
		if err := add(name, b); err != nil {
			return info, err
		}
	}
	for _, name := range []string{"head.lua", "convert.lua"} {
		b, err := os.ReadFile(filepath.Join("engine", name))
		if err != nil {
			return info, err
		}
		if err := add("exile/"+name, b); err != nil {
			return info, err
		}
	}
	j, _ := json.Marshal(info)
	if err := add("exile/engine.json", j); err != nil {
		return info, err
	}
	if err := z.Close(); err != nil {
		return info, err
	}
	if err := f.Close(); err != nil {
		return info, err
	}
	return info, os.Rename(tmp, out)
}

var treeFile = regexp.MustCompile(`^TreeData[\\/](\d+)_(\d+)[\\/]tree\.lua$`)

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
