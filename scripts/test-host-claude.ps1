$ErrorActionPreference = "Stop"

if ($PSVersionTable.PSVersion.Major -lt 7 -and (Get-Command pwsh -ErrorAction SilentlyContinue)) {
    & pwsh -NoProfile -File $PSCommandPath @args
    exit $LASTEXITCODE
}

. "$PSScriptRoot\BuildToolchain.ps1"
Use-PcdashJdk17
$tools = Get-PcdashToolchain (Split-Path $PSScriptRoot -Parent)
$repoRoot = Split-Path $PSScriptRoot -Parent
$app = Join-Path $repoRoot 'app'
$shared = Join-Path $repoRoot 'shared'
$testBuild = Join-Path $app 'build\test-host-claude'
$classesDir = Join-Path $testBuild 'classes'

Remove-Item $testBuild -Recurse -Force -ErrorAction SilentlyContinue
New-Item -ItemType Directory -Path $classesDir -Force | Out-Null

$java = Join-Path $env:JAVA_HOME 'bin\java.exe'
$javac = $tools.javac

# ClaudeAccess has no Android types, so this compiles without android.jar.
Write-Host "Compiling ClaudeAccessTest..."
& $javac -encoding UTF-8 -source 8 -target 8 -sourcepath "$app\src;$app\test;$shared\src" -d $classesDir (Join-Path $app 'test\vn\vuumi\pcdash\ClaudeAccessTest.java')
if ($LASTEXITCODE -ne 0) {
    throw "javac compilation failed"
}

Write-Host "Executing ClaudeAccessTest..."
& $java -cp $classesDir vn.vuumi.pcdash.ClaudeAccessTest
if ($LASTEXITCODE -ne 0) {
    throw "ClaudeAccessTest failed"
}
