@echo off
setlocal
if exist "%ProgramFiles%\PowerShell\7\pwsh.exe" (
    set "PWSH_EXE=%ProgramFiles%\PowerShell\7\pwsh.exe"
) else (
    where pwsh.exe >nul 2>&1
    if errorlevel 1 (
        echo PowerShell 7.6 LTS or later is required.
        pause
        exit /b 1
    )
    set "PWSH_EXE=pwsh.exe"
)
"%PWSH_EXE%" -NoProfile -File "%~dp0scripts\setup_esp32.ps1" -Transport LoRa
