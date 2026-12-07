param(
    [string]$Version = "latest",
    [string]$Repo = $(if ($env:JDKM_REPO) { $env:JDKM_REPO } else { "Amanuel-Mekashaw/jdk-manager" }),
    [string]$InstallDir = "$env:LOCALAPPDATA\jdkm\bin"
)

$ErrorActionPreference = "Stop"

$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
    "ARM64" { "arm64" }
    "AMD64" { "amd64" }
    default { throw "Unsupported architecture: $env:PROCESSOR_ARCHITECTURE" }
}

if ($Version -eq "latest") {
    $release = Invoke-RestMethod "https://api.github.com/repos/$Repo/releases/latest"
    $Version = $release.tag_name.TrimStart("v")
}

$zipName = "jdkm_${Version}_windows_${arch}.zip"
$baseUrl = "https://github.com/$Repo/releases/download/v$Version"
$tmpDir = Join-Path ([IO.Path]::GetTempPath()) ("jdkm-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmpDir | Out-Null

try {
    $zipPath = Join-Path $tmpDir $zipName
    $sumPath = Join-Path $tmpDir "checksums.txt"
    Write-Host "Downloading jdkm v$Version ($arch)..."
    Invoke-WebRequest -Uri "$baseUrl/$zipName" -OutFile $zipPath
    Invoke-WebRequest -Uri "$baseUrl/checksums.txt" -OutFile $sumPath

    $expected = (Get-Content $sumPath | Where-Object { $_ -match "\s+$zipName$" } | Select-Object -First 1) -split "\s+" | Select-Object -First 1
    if (-not $expected) { throw "Checksum entry not found for $zipName" }
    $actual = (Get-FileHash -Algorithm SHA256 $zipPath).Hash.ToLower()
    if ($actual -ne $expected.ToLower()) {
        throw "SHA-256 mismatch: expected $expected, got $actual"
    }

    New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
    Expand-Archive -Path $zipPath -DestinationPath $tmpDir -Force
    Copy-Item -Path (Join-Path $tmpDir "jdkm.exe") -Destination (Join-Path $InstallDir "jdkm.exe") -Force

    Write-Host "Installed jdkm.exe to $InstallDir"
    Write-Host "Add $InstallDir to PATH if needed, then run: jdkm setup"
} finally {
    Remove-Item -Recurse -Force $tmpDir -ErrorAction SilentlyContinue
}
