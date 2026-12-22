@echo off
setlocal
chcp 65001 >nul
set "CTL=%~dp0local\bin\rf4ctl.exe"
if /i "%~1"=="compiler" goto build
if exist "%CTL%" goto run
:build
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0outils\preparer.ps1"
if errorlevel 1 exit /b 1
if /i "%~1"=="compiler" exit /b 0
:run
"%CTL%" %*
exit /b %errorlevel%
