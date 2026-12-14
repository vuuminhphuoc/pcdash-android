[CmdletBinding()]
param(
    [string]$SourceDir = "$PSScriptRoot\build",
    [string]$TaskName = "PcAgentCpuTempHelper",
    [switch]$Uninstall
)

# Chay mot lan voi quyen Administrator. Helper chay quyen cao nhat nen exe va dll duoc cai vao
# Program Files (chi admin ghi duoc) va tep ket qua nam trong ProgramData voi ACL chat,
# de tien trinh quyen thuong khong the thay the file hoac tro duong ghi di noi khac.

$ErrorActionPreference = "Stop"

$isAdmin = ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
if (-not $isAdmin) {
    Write-Error "Script nay can quyen Administrator. Mo PowerShell bang 'Run as Administrator' roi chay lai."
    exit 1
}

$installDir = Join-Path $env:ProgramFiles "PcAgentCpuTemp"
$dataDir = Join-Path $env:ProgramData "PcAgentCpuTemp"
$exeInstalled = Join-Path $installDir "CpuTempHelper.exe"
$legacyDriverService = "R0CpuTempHelper"

# Ban truoc (LibreHardwareMonitorLib 0.9.3) tu giai nen driver WinRing0 thanh CpuTempHelper.sys va tao service
# kernel R0CpuTempHelper. Defender chan driver nay (VulnerableDriver:WinNT/Winring0). Go service va file do.
function Remove-LegacyWinRing0 {
    $old = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try {
        sc.exe query $legacyDriverService 2>&1 | Out-Null
        if ($LASTEXITCODE -eq 0) {
            Write-Host "Dang go driver WinRing0 cu ($legacyDriverService)..."
            sc.exe stop $legacyDriverService 2>&1 | Out-Null
            sc.exe delete $legacyDriverService 2>&1 | Out-Null
        }
    } finally { $ErrorActionPreference = $old }
    $legacySys = Join-Path $installDir "CpuTempHelper.sys"
    if (Test-Path $legacySys) {
        Remove-Item $legacySys -Force -ErrorAction SilentlyContinue
        if (Test-Path $legacySys) {
            Write-Warning "Chua xoa duoc $legacySys (driver con nap). Khoi dong lai may roi chay lai script nay."
        }
    }
}

function Test-PawnIoInstalled {
    if (Get-Service -Name "PawnIO" -ErrorAction SilentlyContinue) { return $true }
    $keys = "HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\*", "HKLM:\Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\*"
    return [bool](Get-ItemProperty $keys -ErrorAction SilentlyContinue | Where-Object { $_.DisplayName -like "PawnIO*" })
}

# Dung tac vu neu dang chay. Lan cai dau chua co tac vu, schtasks ghi loi ra stderr; Windows PowerShell 5.1
# voi ErrorActionPreference = Stop coi do la loi dung script, nen bo qua loi o day.
function Stop-HelperTask {
    $old = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try { schtasks.exe /end /tn $TaskName 2>&1 | Out-Null } finally { $ErrorActionPreference = $old }
}

function Set-AdminOnlyWrite([string]$dir, [bool]$usersRead) {
    $acl = New-Object System.Security.AccessControl.DirectorySecurity
    $acl.SetAccessRuleProtection($true, $false)
    $inherit = [System.Security.AccessControl.InheritanceFlags]"ContainerInherit,ObjectInherit"
    $prop = [System.Security.AccessControl.PropagationFlags]::None
    $allow = [System.Security.AccessControl.AccessControlType]::Allow
    foreach ($sid in @("S-1-5-18", "S-1-5-32-544")) {
        $id = New-Object System.Security.Principal.SecurityIdentifier($sid)
        $acl.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule($id, "FullControl", $inherit, $prop, $allow)))
    }
    if ($usersRead) {
        $id = New-Object System.Security.Principal.SecurityIdentifier("S-1-5-32-545")
        $acl.AddAccessRule((New-Object System.Security.AccessControl.FileSystemAccessRule($id, "ReadAndExecute", $inherit, $prop, $allow)))
    }
    Set-Acl -Path $dir -AclObject $acl
}

if ($Uninstall) {
    Write-Host "Dang xoa tac vu '$TaskName' va thu muc cai dat..."
    Stop-HelperTask
    $old = $ErrorActionPreference
    $ErrorActionPreference = "Continue"
    try { schtasks.exe /delete /tn $TaskName /f 2>&1 | Out-Null } finally { $ErrorActionPreference = $old }
    Get-Process CpuTempHelper -ErrorAction SilentlyContinue | Stop-Process -Force
    Remove-LegacyWinRing0
    if (Test-Path $installDir) { Remove-Item $installDir -Recurse -Force -ErrorAction Continue }
    if (Test-Path $dataDir) { Remove-Item $dataDir -Recurse -Force }
    Write-Host "Da go cai dat."
    return
}

if (-not [Environment]::Is64BitOperatingSystem) {
    throw "CpuTempHelper can Windows 64-bit (LibreHardwareMonitorLib chi co ban x64)."
}

# LibreHardwareMonitorLib doc cam bien CPU qua driver PawnIO (driver co chu ky, cai rieng).
# Script khong tu cai driver kernel: nguoi dung cai PawnIO mot lan.
if (-not (Test-PawnIoInstalled)) {
    Write-Error "Chua cai driver PawnIO. Cai bang lenh: winget install namazso.PawnIO  (hoac tu https://pawnio.eu), roi chay lai script nay."
    exit 1
}

$manifest = Import-PowerShellDataFile (Join-Path $PSScriptRoot "cputemp-files.psd1")
$srcExe = Join-Path $SourceDir "CpuTempHelper.exe"
$srcConfig = "$srcExe.config"
$srcDlls = @($manifest.Packages | ForEach-Object { Join-Path $SourceDir (Split-Path $_.Entry -Leaf) })
foreach ($f in @($srcExe, $srcConfig) + $srcDlls) {
    if (-not (Test-Path $f)) { throw "Khong thay $f. Chay agent\build_cputemp_helper.ps1 truoc." }
}

# Moi dll phai dung ban da ghim hash.
foreach ($p in $manifest.Packages) {
    $dll = Join-Path $SourceDir (Split-Path $p.Entry -Leaf)
    $dllHash = (Get-FileHash $dll -Algorithm SHA256).Hash
    if ($dllHash -ne $p.DllSha256) { throw "$(Split-Path $dll -Leaf) sai hash ($dllHash)." }
}
$exeHash = (Get-FileHash $srcExe -Algorithm SHA256).Hash
Write-Host "CpuTempHelper.exe SHA-256: $exeHash"

foreach ($d in @($installDir, $dataDir)) {
    if (-not (Test-Path $d)) { New-Item -ItemType Directory -Path $d -Force | Out-Null }
}
Stop-HelperTask
Get-Process CpuTempHelper -ErrorAction SilentlyContinue | Stop-Process -Force
Remove-LegacyWinRing0

Set-AdminOnlyWrite $installDir $true
Set-AdminOnlyWrite $dataDir $true
# Bo dll cu khong con trong danh sach, roi chep ban moi.
$keep = @($srcDlls | ForEach-Object { Split-Path $_ -Leaf })
Get-ChildItem $installDir -Filter *.dll | Where-Object { $keep -notcontains $_.Name } | Remove-Item -Force
Copy-Item $srcExe $exeInstalled -Force
Copy-Item $srcConfig "$exeInstalled.config" -Force
foreach ($dll in $srcDlls) { Copy-Item $dll $installDir -Force }

Write-Host "Dang tao tac vu '$TaskName' (chay quyen cao nhat khi dang nhap)..."
# Dung cmdlet thay cho schtasks /tr: Windows PowerShell 5.1 lam roi dau ngoac kep quanh duong dan co dau
# cach ("C:\Program Files\..."), tac vu se tro toi "C:\Program". Khong gioi han thoi gian chay (schtasks mac
# dinh dung tac vu sau 72 gio).
$me = "$env:USERDOMAIN\$env:USERNAME"
$action = New-ScheduledTaskAction -Execute $exeInstalled
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $me
$principal = New-ScheduledTaskPrincipal -UserId $me -LogonType Interactive -RunLevel Highest
$settings = New-ScheduledTaskSettingsSet -ExecutionTimeLimit ([TimeSpan]::Zero) -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries
Register-ScheduledTask -TaskName $TaskName -Action $action -Trigger $trigger -Principal $principal -Settings $settings -Force | Out-Null
Start-ScheduledTask -TaskName $TaskName

Write-Host "Xong. Cai dat tai $installDir, ket qua ghi vao $dataDir\cputemp.txt."
Write-Host "Go cai dat: chay lai script voi -Uninstall."
