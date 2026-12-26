@echo off
setlocal
set "ROOT=%~dp0.."
rem Prefer a toolchain inside the project; fall back to the sibling directory so
rem the source tree stays small when the Go distribution is kept elsewhere.
set "TOOLCHAIN=%ROOT%\.toolchain"
if exist "%ROOT%\.toolchain\go\bin\go.exe" goto :found
if exist "%ROOT%\..\kernpad-toolchain\go\bin\go.exe" (
  set "TOOLCHAIN=%ROOT%\..\kernpad-toolchain"
  goto :found
)
echo [kernpad] Go toolchain not found. Set KERNPAD_GOROOT or place Go under .toolchain\go 1>&2
exit /b 1
:found
set "GOROOT=%TOOLCHAIN%\go"
set "GOPATH=%TOOLCHAIN%\gopath"
set "GOCACHE=%TOOLCHAIN%\gocache"
set "GOTMPDIR=%TOOLCHAIN%\tmp"
set "TEMP=%GOTMPDIR%"
set "TMP=%GOTMPDIR%"
set "GOPROXY=https://goproxy.cn,direct"
set "GOSUMDB=off"
set "GOTOOLCHAIN=local"
set "GOFLAGS=-mod=mod"
set "CGO_ENABLED=0"
if not exist "%GOCACHE%" mkdir "%GOCACHE%"
if not exist "%GOTMPDIR%" mkdir "%GOTMPDIR%"
"%GOROOT%\bin\go.exe" %*
