param()

$ErrorActionPreference = 'SilentlyContinue'
Stop-ScheduledTask -TaskName 'Kernpad'
Unregister-ScheduledTask -TaskName 'Kernpad' -Confirm:$false
Write-Host "已删除自启任务 Kernpad。" -ForegroundColor Yellow
Write-Host "程序与数据仍保留；彻底删除请用 uninstall.ps1 -PurgeData。" -ForegroundColor DarkGray
