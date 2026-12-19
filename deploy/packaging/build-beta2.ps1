param(
    [string]$Version = "0.2.0-beta.2",
    [switch]$Sign
)

$rids = @("win-x64", "linux-x64", "osx-x64", "osx-arm64")
$artifacts = "artifacts/$Version"
New-Item -ItemType Directory -Force -Path $artifacts | Out-Null

foreach ($rid in $rids) {
    Write-Host "=== Building $rid ===" -ForegroundColor Cyan
    $outDir = "$artifacts/$rid"
    dotnet publish src/PCL.Server.Desktop/PCL.Server.Desktop.csproj `
        -c Release -r $rid --self-contained `
        -p:PublishSingleFile=true -p:PublishTrimmed=false `
        -p:IncludeNativeLibrariesForSelfExtract=true `
        -p:EnableCompressionInSingleFile=true `
        -p:DebugType=None -p:DebugSymbols=false `
        -p:Version=$Version `
        -o $outDir
    if (-not $?) { Write-Error "发布 $rid 失败"; exit 1 }
    
    $exe = if ($rid.StartsWith("win")) { "$outDir/PCL.Server.Desktop.exe" } else { "$outDir/PCL.Server.Desktop" }
    $sha = (Get-FileHash -Algorithm SHA256 $exe).Hash
    Write-Host "$rid SHA256: $sha"
    $sha | Set-Content "$artifacts/$rid.sha256"
}

Write-Host "=== Build complete ===" -ForegroundColor Green
Write-Host "Artifacts in $artifacts"
Get-ChildItem "$artifacts/*.sha256" | ForEach-Object { Write-Host "$($_.BaseName): $(Get-Content $_)" }
