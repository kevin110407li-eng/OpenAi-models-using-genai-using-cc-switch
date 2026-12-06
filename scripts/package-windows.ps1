param(
    [string]$Version = "1.1.0"
)

$ErrorActionPreference = "Stop"
if ($Version -notmatch '^\d+\.\d+\.\d+$') { throw "Expected a semantic version such as 1.1.0" }
$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root "build\bin\genai-openai-bridge.exe"
if (-not (Test-Path -LiteralPath $exe)) { throw "Build genai-openai-bridge.exe with wails build first" }
$release = Join-Path $root "dist\release\v$Version"
$stage = Join-Path $release "genai-openai-bridge-v$Version-windows-amd64"
$zip = Join-Path $release "genai-openai-bridge-v$Version-windows-amd64.zip"
if (Test-Path -LiteralPath $zip) { throw "Package already exists: $zip. Use a new version or move the previous package first." }
New-Item -ItemType Directory -Path $stage -Force | Out-Null

# Explicit allowlist: never package settings, environment files, logs, or reports.
Copy-Item -LiteralPath $exe -Destination (Join-Path $stage "genai-openai-bridge.exe")
Copy-Item -LiteralPath (Join-Path $root "README.md") -Destination $stage
Copy-Item -LiteralPath (Join-Path $root "LICENSE") -Destination $stage
Copy-Item -LiteralPath (Join-Path $root "docs\QUICKSTART.md") -Destination $stage
$exeHash = (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash.ToLowerInvariant()
"$exeHash  genai-openai-bridge.exe" | Set-Content -LiteralPath (Join-Path $stage "SHA256SUMS.txt") -Encoding ASCII
Compress-Archive -Path (Join-Path $stage "*") -DestinationPath $zip -CompressionLevel Optimal
Copy-Item -LiteralPath $exe -Destination (Join-Path $release "genai-openai-bridge.exe")
$zipHash = (Get-FileHash -LiteralPath $zip -Algorithm SHA256).Hash.ToLowerInvariant()
@("$exeHash  genai-openai-bridge.exe", "$zipHash  $(Split-Path -Leaf $zip)") | Set-Content -LiteralPath (Join-Path $release "SHA256SUMS.txt") -Encoding ASCII
Get-Item -LiteralPath $zip, (Join-Path $release "genai-openai-bridge.exe"), (Join-Path $release "SHA256SUMS.txt") | Select-Object Name, Length
