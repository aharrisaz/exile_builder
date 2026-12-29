# Builds dist\ExileBuilder.exe (the app) and dist\ExileBuilderBot.exe (the Discord bot).
# Pass -Pob if Path of Building 2 is somewhere else.
param([string]$Pob = "..\PathOfBuilding-PoE2")
$ErrorActionPreference = "Stop"
Push-Location $PSScriptRoot
try {
    go run ./cmd/pack -pob $Pob
    if ($LASTEXITCODE) { exit $LASTEXITCODE }
    go build -trimpath -ldflags "-H=windowsgui -s -w" -o dist\ExileBuilder.exe .
    if ($LASTEXITCODE) { exit $LASTEXITCODE }
    go build -trimpath -ldflags "-s -w" -o dist\ExileBuilderBot.exe ./cmd/bot
    if ($LASTEXITCODE) { exit $LASTEXITCODE }
    Write-Output "Built dist\ExileBuilder.exe and dist\ExileBuilderBot.exe"
} finally { Pop-Location }
