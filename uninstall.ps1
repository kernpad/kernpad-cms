param(
  [string]$Dir = "$env:LOCALAPPDATA\Kernpad",
  [switch]$PurgeData
)

$ErrorActionPreference = 'SilentlyContinue'
Get-CimInstance Win32_Process -Filter "Name='kernpad.exe'" | Where-Object { $_.ExecutablePath -eq (Join-Path $Dir 'kernpad.exe') } | ForEach-Object {
  Stop-Process -Id $_.ProcessId -Force
}

$programs = [Environment]::GetFolderPath('Programs')
Remove-Item (Join-Path $programs 'Kernpad.lnk') -Force
$desk = [Environment]::GetFolderPath('Desktop')
Remove-Item (Join-Path $desk 'Kernpad.lnk') -Force

if ($PurgeData) {
  Remove-Item $Dir -Recurse -Force
  Write-Host "已卸载并删除程序与数据：$Dir" -ForegroundColor Yellow
} else {
  Remove-Item (Join-Path $Dir 'kernpad.exe') -Force
  Remove-Item (Join-Path $Dir 'start.bat') -Force
  Write-Host "已卸载程序，保留数据目录：$Dir" -ForegroundColor Yellow
  Write-Host "如需彻底删除，执行：.\uninstall.ps1 -PurgeData"
}
