#requires -Version 5.1
<#
.SYNOPSIS
    Headless Edge smoke check for public pages and the admin login shell.
    Usage: powershell -File scripts/browser_smoke.ps1 -BaseUrl http://127.0.0.1:8080
#>
param(
    [string]$BaseUrl = 'http://127.0.0.1:8080',
    [string]$EdgePath = ''
)
$ErrorActionPreference = 'Stop'
$base = $BaseUrl.TrimEnd('/')
$candidates = @(
    $EdgePath,
    'C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe',
    'C:\Program Files\Microsoft\Edge\Application\msedge.exe'
) | Where-Object { $_ -and (Test-Path $_) }
if (-not $candidates) { Write-Host 'FAIL Edge not found'; exit 1 }
$edge = @($candidates)[0]
$checks = @(
    @{ Path = '/'; Text = 'Kernpad'; Name = 'home' },
    @{ Path = '/search'; Text = 'name="q"'; Name = 'search' },
    @{ Path = '/admin/login'; Text = 'id="app"'; Name = 'admin-login' }
)
$tmp = Join-Path $env:TEMP ('kernpad-smoke-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $tmp | Out-Null
$failed = 0
$index = 0
try {
    foreach ($c in $checks) {
        $index++
        $url = $base + $c.Path
        $errFile = Join-Path $tmp ("err-{0}.txt" -f $index)
        $profile = Join-Path $tmp ("profile-{0}" -f $index)
        $cmd = "`"$edge`" --headless=new --disable-gpu --no-first-run --no-default-browser-check --user-data-dir=`"$profile`" --virtual-time-budget=6000 --dump-dom `"$url`" 2>`"$errFile`""
        $dom = & cmd /c $cmd | Out-String
        if ($dom -and $dom.Contains($c.Text)) {
            Write-Host ("PASS browser.{0}" -f $c.Name)
        } else {
            Write-Host ("FAIL browser.{0} missing text '{1}'" -f $c.Name, $c.Text)
            $failed++
        }
    }
} finally {
    Remove-Item -Recurse -Force -LiteralPath $tmp -ErrorAction SilentlyContinue
}
if ($failed -gt 0) { exit 1 }
Write-Host 'ALL BROWSER SMOKE CHECKS PASSED'
