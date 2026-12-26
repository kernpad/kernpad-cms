param(
  [int]$Port = 8080,
  [string]$Dir = "$env:LOCALAPPDATA\Kernpad",
  [switch]$StartNow
)

$ErrorActionPreference = 'Stop'
$exe = Join-Path $Dir 'kernpad.exe'
if (-not (Test-Path $exe)) { Write-Host "未找到 $exe，请先运行 install.ps1 安装。" -ForegroundColor Red; exit 1 }

$task = 'Kernpad'
if (Get-ScheduledTask -TaskName $task -ErrorAction SilentlyContinue) {
  Write-Host "已存在计划任务 $task，更新配置..." -ForegroundColor Yellow
  Unregister-ScheduledTask -TaskName $task -Confirm:$false
}

$action = New-ScheduledTaskAction -Execute $exe -Argument "-addr 127.0.0.1:$Port" -WorkingDirectory $Dir
$trigger = New-ScheduledTaskTrigger -AtLogOn -User $env:USERNAME
$settings = New-ScheduledTaskSettingsSet -AllowStartIfOnBatteries -DontStopIfGoingOnBatteries -RestartCount 3 -RestartInterval (New-TimeSpan -Minutes 1)
Register-ScheduledTask -TaskName $task -Action $action -Trigger $trigger -Settings $settings -Description 'Kernpad 内容系统（登录自启）' | Out-Null

Write-Host "已注册登录自启任务：$task（端口 $Port）" -ForegroundColor Green
Write-Host "数据目录：$Dir\data" -ForegroundColor DarkGray

if ($StartNow) {
  Start-ScheduledTask -TaskName $task
  Write-Host "已启动，站点：http://127.0.0.1:$Port/" -ForegroundColor Cyan
}

Write-Host ""
Write-Host "取消自启：powershell -ExecutionPolicy Bypass -File .\uninstall-service.ps1" -ForegroundColor DarkGray
