@echo off
pwsh.exe -NoProfile -File "%~dp0Windows-Admin.ps1"
if errorlevel 1 pause
