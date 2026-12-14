param(
    [string]$Out = "$PSScriptRoot\CpuTempHelper.exe"
)

$ErrorActionPreference = "Stop"

$csc = "C:\Windows\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
if (-not (Test-Path $csc)) { $csc = "C:\Windows\Microsoft.NET\Framework\v4.0.30319\csc.exe" }
if (-not (Test-Path $csc)) { throw "csc.exe not found (install .NET Framework)" }
$netstandard = Join-Path (Split-Path $csc) "netstandard.dll"

$repoRoot = (Resolve-Path "$PSScriptRoot\..").Path
$lhmDir = Join-Path $repoRoot "tools\lhm"
& (Join-Path $PSScriptRoot "download_lhm.ps1") -TargetDir $lhmDir | Out-Null

$manifest = Import-PowerShellDataFile (Join-Path $PSScriptRoot "cputemp-files.psd1")
$dlls = @($manifest.Packages | ForEach-Object { Join-Path $lhmDir (Split-Path $_.Entry -Leaf) })
$lhmDll = Join-Path $lhmDir "LibreHardwareMonitorLib.dll"

$src = "$PSScriptRoot\CpuTempHelper.cs"
if ($Out.EndsWith("\") -or (Test-Path $Out -PathType Container)) {
    $out = Join-Path $Out "CpuTempHelper.exe"
} else {
    $out = $Out
}

$outDir = Split-Path -Parent $out
if (-not $outDir) { $outDir = (Get-Location).Path }
if (-not (Test-Path $outDir)) {
    New-Item -ItemType Directory -Path $outDir -Force | Out-Null
}

# LibreHardwareMonitorLib 0.9.6 is an x64 assembly, so the helper must run as a 64-bit process.
# winexe: the logon task runs it in the user's session, and a console app would open a black window there.
$refs = @("/r:$lhmDll")
if (Test-Path $netstandard) { $refs += "/r:$netstandard" }
for ($i = 0; $i -lt 5; $i++) {
    & $csc /nologo /optimize+ /platform:x64 /target:winexe $refs /out:"$out" "$src"
    if ($LASTEXITCODE -eq 0) { break }
    Start-Sleep -Milliseconds 200
}
if ($LASTEXITCODE -ne 0) { throw "csc failed to build CpuTempHelper" }

# The libraries were built against slightly different versions of System.Memory and friends. .NET Framework
# needs binding redirects to the versions shipped next to the exe, or it fails to load them at run time.
$redirects = foreach ($dll in $dlls) {
    $name = [System.Reflection.AssemblyName]::GetAssemblyName($dll)
    $token = $name.GetPublicKeyToken()
    if (-not $token -or $token.Length -eq 0) { continue }
    $tokenHex = -join ($token | ForEach-Object { $_.ToString("x2") })
    "      <dependentAssembly>`r`n" +
    "        <assemblyIdentity name=`"$($name.Name)`" publicKeyToken=`"$tokenHex`" culture=`"neutral`" />`r`n" +
    "        <bindingRedirect oldVersion=`"0.0.0.0-$($name.Version)`" newVersion=`"$($name.Version)`" />`r`n" +
    "      </dependentAssembly>"
}
$config = @"
<?xml version="1.0" encoding="utf-8"?>
<configuration>
  <startup>
    <supportedRuntime version="v4.0" sku=".NETFramework,Version=v4.7.2" />
  </startup>
  <runtime>
    <assemblyBinding xmlns="urn:schemas-microsoft-com:asm.v1">
$($redirects -join "`r`n")
    </assemblyBinding>
  </runtime>
</configuration>
"@
[IO.File]::WriteAllText("$out.config", $config, (New-Object System.Text.UTF8Encoding($false)))

foreach ($dll in $dlls) {
    Copy-Item -Path $dll -Destination $outDir -Force
}
# An older build left the 0.9.3 library and the WinRing0 driver it extracted here.
Remove-Item (Join-Path $outDir "CpuTempHelper.sys") -Force -ErrorAction SilentlyContinue

"OK: $out"
