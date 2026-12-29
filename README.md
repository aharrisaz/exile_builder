# Exile Builder

Puts a Path of Building 2 build into Path of Exile 2's in-game build planner.

Open `ExileBuilder.exe`, paste a [pobb.in](https://pobb.in) link or a Path of Building code, check the summary and press **Save to planner**. It opens in your browser but runs only on your PC, and closes itself shortly after you close the page. You don't need Path of Building installed.

- Builds with several stages (Act 1, Act 3, Endgame…) become one planner file per stage.
- Passives are listed in an order you can take them in: each one connects to those before it. It isn't necessarily the strongest order.
- Gear shows the full name and stats. Jewels are listed with their socket.
- Disabled skills are skipped, and basic attacks are only kept when they have supports.
- Anything that can't be converted is listed under "Left out".
- Replacing a build keeps the old one in `Documents\Exile Builder backups`.

Windows may warn about an unknown publisher the first time, because the app isn't signed.

## Discord bot

`ExileBuilderBot.exe` adds a `/build` command to your Discord server. Give it a pobb.in link, or attach a text file with a Path of Building code, and it replies with a file per stage. It works while its window is open on your PC.

Setting it up, once:

1. In the [Discord Developer Portal](https://discord.com/developers/applications), create a **New Application**. Its name is the bot's name.
2. Under **Installation**, set **Install Link** to **None** and save. Then under **Bot**, turn off **Public Bot** and save, so only you can add it to servers.
3. Under **Bot**, press **Reset Token** and copy the token. Treat it like a password.
4. Start `ExileBuilderBot.exe` and paste the token. It is stored encrypted for your Windows account.
5. Open the link the bot prints, and pick your server.

To use another token later, run `ExileBuilderBot.exe -new-token`.

## Building it

Needs Windows, [Go](https://go.dev) and a Path of Building 2 folder (by default `..\PathOfBuilding-PoE2`).

```powershell
.\build.ps1
```

## After a game patch

Update Path of Building 2 first, then:

```powershell
go run ./cmd/pack -publish
```

This packs the new data, runs the tests and publishes it to this repo's `data` release. Installed apps pick it up the next time they start. The repo has to be public for that to work.

## How it works

The app carries a trimmed copy of Path of Building's own Lua code and game data, and runs it in a separate hidden process. `engine/convert.lua` starts from Path of Building's own planner export, then orders the passives and adds what that export leaves out. The tests compare the result with the untouched export; those that need real builds read them from `testdata/local`, which is not in the repo.

Path of Building Community is MIT licensed; its licence is inside the data pack. Game data belongs to Grinding Gear Games. This project isn't affiliated with either.
