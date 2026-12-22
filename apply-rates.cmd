@echo off
setlocal
call "%~dp0rf4.cmd" taux appliquer
if errorlevel 1 goto end
:end
set "CODE=%errorlevel%"
if not defined RF4_SANS_PAUSE pause
exit /b %CODE%
