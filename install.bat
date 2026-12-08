@echo off
setlocal
rem Relay installer wrapper for Command Prompt.
rem Runs install.ps1 next to this file with the execution policy bypassed.

set "SCRIPT_DIR=%~dp0"
if not exist "%SCRIPT_DIR%install.ps1" (
    echo install.ps1 was not found next to install.bat. >&2
    exit /b 1
)

powershell -NoProfile -ExecutionPolicy Bypass -File "%SCRIPT_DIR%install.ps1" %*
set "RESULT=%ERRORLEVEL%"

if not "%RESULT%"=="0" (
    echo.
    echo Relay installation failed. See the message above.
    pause
)

exit /b %RESULT%
