// Command pack builds internal/builtin/engine.zip from a Path of Building 2 folder,
// and with -publish puts it on GitHub for every installed app to pick up.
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
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/aharrisaz/exile_builder/internal/pack"
)

const releaseTag = "data"

func main() {
	log.SetFlags(0)
	pob := flag.String("pob", `..\PathOfBuilding-PoE2`, "Path of Building 2 folder")
	publish := flag.Bool("publish", false, "publish to the GitHub release that installed apps read")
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
	if !*publish {
		return
	}

	fmt.Println("Checking it before publishing...")
	run("go", "test", "-count=1", "./...")
	sum := sha256.Sum256(b)
	info.File, info.SHA256 = "engine-"+info.ID+".zip", hex.EncodeToString(sum[:])
	dir, err := os.MkdirTemp("", "exile-pack-")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(dir)
	zipPath, jsonPath := filepath.Join(dir, info.File), filepath.Join(dir, "engine.json")
	j, _ := json.MarshalIndent(info, "", "  ")
	if err := os.WriteFile(zipPath, b, 0o644); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile(jsonPath, j, 0o644); err != nil {
		log.Fatal(err)
	}
	if exec.Command("gh", "release", "view", releaseTag).Run() != nil {
		run("gh", "release", "create", releaseTag, "--latest=false", "--title", "Game data", "--notes", "Game data that the app downloads by itself.")
	}
	// The zip goes first: engine.json must never point at a file that isn't there yet.
	run("gh", "release", "upload", releaseTag, zipPath)
	run("gh", "release", "upload", releaseTag, jsonPath, "--clobber")
	fmt.Println("Published. Installed apps pick it up the next time they start.")
}

func run(name string, args ...string) {
	c := exec.Command(name, args...)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		log.Fatalf("%s failed: %v", name, err)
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
	files := []string{"Launch.lua", "GameVersions.lua", "UpdateCheck.lua", "manifest.xml", "changelog.txt", "help.txt",
		"LICENSE.md", "lua51.dll", "lua-utf8.dll", "vcruntime140.dll"}
	for _, dir := range []string{"Data", "Classes", "Modules", "lua", "TreeData"} {
		err := filepath.WalkDir(filepath.Join(pob, dir), func(p string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && strings.HasSuffix(p, ".lua") {
				rel, _ := filepath.Rel(pob, p)
				files = append(files, rel)
				if t := regexp.MustCompile(`^TreeData[\\/](\d+)_(\d+)[\\/]tree\.lua$`).FindStringSubmatch(rel); t != nil {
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
	for _, name := range files {
		b, err := os.ReadFile(filepath.Join(pob, name))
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
