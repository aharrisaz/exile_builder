# Exile Builder

Puts a Path of Building 2 build into Path of Exile 2's in-game build planner.

Download `ExileBuilder.exe` from the [latest release](https://github.com/aharrisaz/exile_builder/releases/latest) and open it. Paste a [pobb.in](https://pobb.in) link or a Path of Building code, check the summary and press **Save to planner**. It runs only on your PC, and you don't need Path of Building installed.

- Builds with several stages (Act 1, Act 3, Endgame…) become one planner file per stage.
- Passives are listed in an order you can take them in: each one connects to those before it. It isn't necessarily the strongest order.
- Gear shows the full name and stats. Jewels are listed with their socket.
- Change the gems, gear and notes of each stage before saving, or rename or copy a stage. The passives themselves can't be changed; do that in Path of Building.
- Disabled skills are skipped, and basic attacks are only kept when they have supports.
- Anything that can't be converted is listed under "Left out".
- Replacing a build keeps the old one in `Documents\Exile Builder backups`.
- **Saved builds** lists everything in the planner, also builds from other tools. Rename them there, or delete one or several at once. Deleted builds move to the same backups folder, and **Undo** puts the last ones back.

Windows may warn about an unknown publisher the first time, because the app isn't signed.

It needs Microsoft's WebView2 Runtime, which Windows 11 and most Windows 10 PCs already have. If yours doesn't, the app offers the download page.

## Building it

Needs Windows, [Go](https://go.dev) and a Path of Building 2 folder (by default `..\PathOfBuilding-PoE2`).

```powershell
.\build.ps1
```

The icon and version details are in `rsrc_windows_amd64.syso`. The icon images in `winres` are drawn from the two SVG files in `internal/app/web`. After changing `winres`, make it again:

```powershell
go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --arch amd64
```

## Releasing

Push a version tag. GitHub builds, tests and scans the app, then publishes it:

```powershell
git tag -m "v2.1.0" v2.1.0; git push origin v2.1.0
```

After a game patch, once Path of Building 2 has a new version, publish just the new data. Installed apps pick it up the next time they start:

```powershell
gh workflow run release.yml -f pob_ref=v0.28.0
```

Also update the pinned version in `.github/workflows/build.yml`, so later releases use it.

To check that a download was built here from this code:

```powershell
gh attestation verify ExileBuilder.exe --repo aharrisaz/exile_builder
```

## How it works

The window is drawn by WebView2 from the page in `internal/app/web`. Its requests are answered inside the app, so there is no web server and no open port.

The app carries a trimmed copy of Path of Building's own Lua code and game data, and runs it in a separate hidden process. `engine/convert.lua` starts from Path of Building's own planner export, then orders the passives and adds what that export leaves out. The tests compare the result with the untouched export; those that need real builds read them from `testdata/local`, which is not in the repo.

## License

This project is [MIT licensed](LICENSE). So is Path of Building Community; its license is inside the data pack. The fonts, Cinzel and Alegreya, are under the SIL Open Font License; their licenses are in `internal/app/web/fonts`. Game data belongs to Grinding Gear Games. This project isn't affiliated with either.
