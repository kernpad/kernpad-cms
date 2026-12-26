param(
  [int]$Port = 8080,
  [string]$Dir = "$env:LOCALAPPDATA\Kernpad",
  [switch]$DesktopShortcut,
  [switch]$NoStart
)

$ErrorActionPreference = 'Stop'
$src = Join-Path $PSScriptRoot 'kernpad.exe'
if (-not (Test-Path $src)) { Write-Host "找不到 kernpad.exe，请把 install.ps1 与 kernpad.exe 放在同一目录。" -ForegroundColor Red; exit 1 }

# 停止旧的安装实例（只认安装目录里的进程，不影响别处运行的实例）
Get-CimInstance Win32_Process -Filter "Name='kernpad.exe'" | Where-Object { $_.ExecutablePath -eq (Join-Path $Dir 'kernpad.exe') } | ForEach-Object {
  Write-Host "停止旧实例 PID=$($_.ProcessId)..." -ForegroundColor Yellow
  Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue
}

New-Item -ItemType Directory -Force -Path $Dir | Out-Null
Copy-Item $src (Join-Path $Dir 'kernpad.exe') -Force
if (Test-Path (Join-Path $PSScriptRoot 'start.bat')) { Copy-Item (Join-Path $PSScriptRoot 'start.bat') (Join-Path $Dir 'start.bat') -Force }

$exe = Join-Path $Dir 'kernpad.exe'
$shell = New-Object -ComObject WScript.Shell
$programs = [Environment]::GetFolderPath('Programs')
$lnk = $shell.CreateShortcut((Join-Path $programs 'Kernpad.lnk'))
$lnk.TargetPath = $exe
$lnk.Arguments = "-addr 127.0.0.1:$Port -open"
$lnk.WorkingDirectory = $Dir
$lnk.IconLocation = "$exe,0"
$lnk.Description = 'Kernpad 内容系统'
$lnk.Save()
Write-Host "已创建开始菜单快捷方式：Kernpad" -ForegroundColor Green

if ($DesktopShortcut) {
  $desk = [Environment]::GetFolderPath('Desktop')
  $d = $shell.CreateShortcut((Join-Path $desk 'Kernpad.lnk'))
  $d.TargetPath = $exe
  $d.Arguments = "-addr 127.0.0.1:$Port -open"
  $d.WorkingDirectory = $Dir
  $d.IconLocation = "$exe,0"
  $d.Save()
  Write-Host "已创建桌面快捷方式：Kernpad" -ForegroundColor Green
}

if (-not $NoStart) {
  Start-Process -FilePath $exe -ArgumentList @('-addr', "127.0.0.1:$Port", '-open') -WorkingDirectory $Dir
  Write-Host "已启动，站点地址：http://127.0.0.1:$Port/" -ForegroundColor Cyan
  Write-Host "首次访问会进入安装向导；数据保存在：$Dir\data" -ForegroundColor DarkGray
}
