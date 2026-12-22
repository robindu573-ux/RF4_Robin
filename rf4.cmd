@echo off
setlocal
chcp 65001 >nul
set "CTL=%~dp0local\bin\rf4ctl.exe"
set "NEW=%~dp0outils\version.txt"
set "OLD=%~dp0local\bin\version.txt"
if not exist "%CTL%" goto build
if /i "%~1"=="compiler" goto build
set "V1="
set "V2="
set /p V1=<"%NEW%"
if exist "%OLD%" set /p V2=<"%OLD%"
if "%V1%"=="%V2%" goto run
echo Nouvelle version : mise a jour du serveur...
"%CTL%" arreter
if errorlevel 1 exit /b 1
:build
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0outils\preparer.ps1"
if errorlevel 1 exit /b 1
copy /y "%NEW%" "%OLD%" >nul
if /i "%~1"=="compiler" exit /b 0
:run
"%CTL%" %*
exit /b %errorlevel%
