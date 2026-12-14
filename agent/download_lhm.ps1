[CmdletBinding()]
param(
    [string]$TargetDir
)

# Fetches LibreHardwareMonitorLib and the libraries it needs from NuGet into tools\lhm\, checking the
# SHA-256 of every package and every extracted DLL against agent\cputemp-files.psd1.
$ErrorActionPreference = "Stop"

$repoRoot = (Resolve-Path "$PSScriptRoot\..").Path
if (-not $TargetDir) {
    $TargetDir = Join-Path $repoRoot "tools\lhm"
}
if (-not (Test-Path $TargetDir)) {
    New-Item -ItemType Directory -Path $TargetDir -Force | Out-Null
}

$manifest = Import-PowerShellDataFile (Join-Path $PSScriptRoot "cputemp-files.psd1")
Add-Type -AssemblyName System.IO.Compression.FileSystem
[System.Net.ServicePointManager]::SecurityProtocol = [System.Net.SecurityProtocolType]::Tls12 -bor [System.Net.SecurityProtocolType]::Tls13

# The 0.9.3 DLL carried the WinRing0 driver; drop it if an older download is still here.
$keep = @($manifest.Packages | ForEach-Object { Split-Path $_.Entry -Leaf })
Get-ChildItem $TargetDir -Filter *.dll -ErrorAction SilentlyContinue | Where-Object { $keep -notcontains $_.Name } | Remove-Item -Force

foreach ($p in $manifest.Packages) {
    $dllName = Split-Path $p.Entry -Leaf
    $targetDll = Join-Path $TargetDir $dllName
    if ((Test-Path $targetDll) -and (Get-FileHash $targetDll -Algorithm SHA256).Hash -eq $p.DllSha256) {
        continue
    }

    $idLower = $p.Id.ToLowerInvariant()
    $pkgUrl = "https://api.nuget.org/v3-flatcontainer/$idLower/$($p.Version)/$idLower.$($p.Version).nupkg"
    $tempPkg = Join-Path $env:TEMP ("lhm-" + [guid]::NewGuid().ToString("N") + ".nupkg")
    Write-Host "Downloading $($p.Id) $($p.Version) from NuGet..."
    try {
        Invoke-WebRequest -Uri $pkgUrl -OutFile $tempPkg -UseBasicParsing
        $pkgHash = (Get-FileHash -Path $tempPkg -Algorithm SHA256).Hash
        if ($pkgHash -ne $p.PackageSha256) {
            throw "$($p.Id) $($p.Version): package hash mismatch. Expected $($p.PackageSha256), got $pkgHash"
        }

        $zip = [System.IO.Compression.ZipFile]::OpenRead($tempPkg)
        try {
            $entry = $zip.GetEntry($p.Entry)
            if (-not $entry) { throw "$($p.Entry) not found in $($p.Id) $($p.Version)" }
            $tempDll = "$targetDll.tmp"
            [System.IO.Compression.ZipFileExtensions]::ExtractToFile($entry, $tempDll, $true)
            $dllHash = (Get-FileHash -Path $tempDll -Algorithm SHA256).Hash
            if ($dllHash -ne $p.DllSha256) {
                Remove-Item $tempDll -Force
                throw "${dllName}: hash mismatch. Expected $($p.DllSha256), got $dllHash"
            }
            Move-Item -Path $tempDll -Destination $targetDll -Force
        }
        finally {
            $zip.Dispose()
        }
    }
    finally {
        Remove-Item $tempPkg -Force -ErrorAction SilentlyContinue
    }
}

Write-Host "OK: CPU temperature helper libraries verified in $TargetDir"
return $TargetDir
