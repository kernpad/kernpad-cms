@echo off
setlocal
cd /d "%~dp0"
set PORT=8080
netstat -ano | findstr ":%PORT% " | findstr LISTENING >nul
if %errorlevel%==0 (
  start "" "http://127.0.0.1:%PORT%/"
  exit /b 0
)
start "Kernpad" /min "%~dp0kernpad.exe" -addr 127.0.0.1:%PORT% -open
