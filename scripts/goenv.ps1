# Dot-source this file before running Go commands in this project.
$root = Split-Path -Parent $PSScriptRoot
$env:GOROOT = Join-Path $root '.toolchain\go'
$env:GOPATH = Join-Path $root '.toolchain\gopath'
$env:GOCACHE = Join-Path $root '.toolchain\gocache'
$env:GOTMPDIR = Join-Path $root '.toolchain\tmp'
$env:TEMP = $env:GOTMPDIR
$env:TMP = $env:GOTMPDIR
$env:GOPROXY = 'https://goproxy.cn,direct'
$env:GOSUMDB = 'off'
$env:GOTOOLCHAIN = 'local'
$env:GOFLAGS = '-mod=mod'
$env:CGO_ENABLED = '0'
$env:Path = "$env:GOROOT\bin;$env:Path"
New-Item -ItemType Directory -Force -Path $env:GOCACHE, $env:GOTMPDIR | Out-Null
